// Package agenda connects operator-configured, local calendar and Maildir
// sources. Only the local UI may access them. The model has no agenda tool.
package agenda

import (
	"errors"
	"net/mail"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/lukemuz/breeze/internal/briefing"
	"github.com/lukemuz/breeze/internal/localfile"
)

type Meeting struct {
	AllDay bool       `json:"all_day,omitempty"`
	ID     string     `json:"id"`
	Title  string     `json:"title"`
	Start  time.Time  `json:"start"`
	End    *time.Time `json:"end,omitempty"`
}
type account struct {
	ID       string `json:"id"`
	Address  string `json:"address"`
	Calendar string `json:"calendar"`
	Maildir  string `json:"maildir"`
	Drafts   bool   `json:"drafts"`
}

func (a account) key() string { return briefing.Key("account", a) }

type Follow struct {
	Message       string    `json:"message"`
	Title         string    `json:"title"`
	Due           string    `json:"due"`
	Parent        string    `json:"parent"`
	Correspondent string    `json:"correspondent"`
	Draft         string    `json:"draft,omitempty"`
	Reply         string    `json:"reply,omitempty"`
	Since         time.Time `json:"since"`
}
type Grant struct {
	Mail     bool `json:"mail"`
	Calendar bool `json:"calendar"`
	Drafts   bool `json:"drafts"`
}
type state struct {
	SetAside map[string]bool `json:"set_aside,omitempty"`
	Grant
	Follow   map[string]Follow `json:"follow"`
	DraftIDs map[string]string `json:"draft_ids"`
}
type View struct {
	ID        string     `json:"id"`
	Key       string     `json:"key"`
	Address   string     `json:"address"`
	Available Grant      `json:"available"`
	Enabled   Grant      `json:"enabled"`
	Meetings  []Meeting  `json:"meetings"`
	Messages  []Message  `json:"messages"`
	Follows   []Follow   `json:"follows"`
	Checked   *time.Time `json:"checked,omitempty"`
	Warning   string     `json:"warning,omitempty"`
}
type Command struct {
	Action   string `json:"action"`
	Key      string `json:"key"`
	Grant    Grant  `json:"grant"`
	Message  string `json:"message"`
	Body     string `json:"body"`
	Due      string `json:"due"`
	Approved bool   `json:"approved"`
}
type Store struct {
	mu  sync.Mutex
	Dir string
}

func (s *Store) load() ([]account, map[string]state, error) {
	var conf []account
	states := map[string]state{}
	if err := localfile.Read(filepath.Join(s.Dir, "accounts.json"), &conf); err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, nil, errors.New("cannot read accounts.json")
	}
	if len(conf) == 0 {
		return nil, states, nil
	}
	if err := localfile.Read(filepath.Join(s.Dir, "commitments.json"), &states); err != nil && !errors.Is(err, os.ErrNotExist) || states == nil {
		return nil, nil, errors.New("cannot read commitments.json")
	}
	seen := map[string]bool{}
	for _, a := range conf {
		if a.ID == "" || seen[a.ID] || a.Maildir == "" && a.Calendar == "" || a.Calendar != "" && !filepath.IsAbs(a.Calendar) {
			return nil, nil, errors.New("each account needs a unique id and absolute paths")
		}
		if a.Maildir != "" {
			addr, err := mail.ParseAddress(a.Address)
			if err != nil || addr.Address != a.Address || !filepath.IsAbs(a.Maildir) {
				return nil, nil, errors.New("invalid Maildir path or email address")
			}
		}
		seen[a.ID] = true
	}
	return conf, states, nil
}
func (a account) available() Grant {
	return Grant{Mail: a.Maildir != "", Calendar: a.Calendar != "", Drafts: a.Maildir != "" && a.Drafts}
}
func replies(f Follow, messages []Message) Follow {
	if f.Reply != "" {
		return f
	}
	for _, m := range messages {
		if m.parent != "" && (m.parent == f.Parent || m.parent == f.Draft) && strings.EqualFold(m.From, f.Correspondent) && m.At.After(f.Since) {
			f.Reply = m.ID
			break
		}
	}
	return f
}
func (s *Store) Views(now time.Time, accountKey, selected string) ([]View, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	conf, states, err := s.load()
	if err != nil {
		return nil, err
	}
	list := []View{}
	for _, a := range conf {
		k := a.key()
		if accountKey != "" && k != accountKey {
			continue
		}
		st := states[k]
		v := View{ID: a.ID, Key: k, Address: a.Address, Available: a.available(), Enabled: st.Grant}
		if st.Calendar && v.Available.Calendar {
			v.Meetings, err = calendar(a.Calendar, now)
			if err != nil {
				v.Warning += "Calendar · " + err.Error() + ". "
			}
		}
		if st.Mail && v.Available.Mail {
			v.Messages, err = scanMail(a.Maildir, selected)
			for i, m := range v.Messages {
				v.Messages[i].SetAside = st.SetAside[m.ID]
			}
			if err != nil {
				v.Warning += "Mail · " + err.Error()
			}
			for _, f := range st.Follow {
				v.Follows = append(v.Follows, replies(f, v.Messages))
			}
		}
		if (st.Calendar || st.Mail) && v.Warning == "" {
			v.Checked = &now
		}
		list = append(list, v)
	}
	return list, nil
}
func (s *Store) Apply(cmd Command, now time.Time) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	conf, states, err := s.load()
	if err != nil {
		return "", err
	}
	for _, a := range conf {
		key := a.key()
		if key != cmd.Key {
			continue
		}
		st := states[key]
		result := ""
		switch cmd.Action {
		case "grant":
			g := cmd.Grant
			cap := a.available()
			if g.Mail && !cap.Mail || g.Calendar && !cap.Calendar || g.Drafts && (!cap.Drafts || !g.Mail) {
				return "", errors.New("scope unavailable")
			}
			st.Grant = g
		case "revoke":
			st = state{}
		case "close", "follow", "draft", "sync", "aside", "restore":
			if !st.Mail || a.Maildir == "" {
				return "", errors.New("mail access not granted")
			}
			messages, err := scanMail(a.Maildir, "")
			if err != nil {
				return "", err
			}
			if st.Follow == nil {
				st.Follow = map[string]Follow{}
			}
			if st.DraftIDs == nil {
				st.DraftIDs = map[string]string{}
			}
			for id, f := range st.Follow {
				st.Follow[id] = replies(f, messages)
			}
			var msg Message
			for _, m := range messages {
				if m.ID == cmd.Message {
					msg = m
				}
			}
			if msg.ID == "" && cmd.Action != "close" && cmd.Action != "sync" {
				return "", errors.New("message changed or unavailable")
			}
			switch cmd.Action {
			case "aside":
				if st.SetAside == nil {
					st.SetAside = map[string]bool{}
				}
				st.SetAside[msg.ID] = true
			case "restore":
				delete(st.SetAside, msg.ID)
			case "follow":
				if _, err = time.Parse("2006-01-02", cmd.Due); err != nil || len(cmd.Body) > 400 || strings.TrimSpace(cmd.Body) == "" {
					return "", errors.New("enter a short commitment and due date")
				}
				st.Follow[msg.ID] = Follow{Message: msg.ID, Title: cmd.Body, Due: cmd.Due, Parent: msg.mid, Correspondent: msg.From, Draft: st.DraftIDs[msg.ID], Since: now}
			case "draft":
				if !cmd.Approved || !st.Drafts || !a.Drafts {
					return "", errors.New("approve the draft for this mailbox first")
				}
				result, err = writeDraft(a, msg, cmd.Body)
				if err != nil {
					return "", err
				}
				st.DraftIDs[msg.ID] = result
				if f, ok := st.Follow[msg.ID]; ok {
					f.Draft = result
					st.Follow[msg.ID] = f
				}
			case "close":
				delete(st.Follow, cmd.Message)
			}
		default:
			return "", errors.New("unknown account action")
		}
		if st.Mail || st.Calendar {
			states[key] = st
		} else {
			delete(states, key)
		}
		return result, localfile.Save(filepath.Join(s.Dir, "commitments.json"), states)
	}
	return "", errors.New("account configuration changed or unavailable")
}
func (s *Store) Brief(now time.Time) ([]briefing.Item, error) {
	list, err := s.Views(now, "", "")
	if err != nil {
		return nil, err
	}
	var items []briefing.Item
	for _, a := range list {
		if a.Warning != "" {
			items = append(items, briefing.Item{ID: briefing.Key("warning", a.Key), Kind: "warning", Title: a.ID, Detail: a.Warning, At: now})
		}
		for _, m := range a.Meetings {
			if m.Start.After(now.Add(36*time.Hour)) || m.End != nil && !m.End.After(now) || m.End == nil && m.Start.Before(now) && !m.AllDay {
				continue
			}
			title := m.Title
			detail := a.ID + " · " + m.Start.Format("Mon 15:04 MST")
			if m.AllDay {
				detail = a.ID + " · " + m.Start.Format("Mon Jan 2") + " · All day"
			} else if m.End != nil {
				detail += " – " + m.End.Format("15:04 MST")
			}
			items = append(items, briefing.Item{ID: briefing.Key("meeting", a.Key, m), Kind: "meeting", Title: title, Detail: detail, At: m.Start, Account: a.Key, AllDay: m.AllDay})
		}
		for _, f := range a.Follows {
			if f.Reply != "" {
				continue
			}
			items = append(items, briefing.Item{ID: briefing.Key("follow", a.Key, f), Kind: "follow", Message: f.Message, Title: f.Title, Detail: a.ID + " · Awaiting " + f.Correspondent, Due: f.Due, At: f.Since, Account: a.Key})
		}
		for _, m := range a.Messages {
			if m.SetAside || !m.Promise || m.At.Before(now.AddDate(0, 0, -7)) {
				continue
			}
			found := false
			for _, f := range a.Follows {
				if f.Message == m.ID || f.Reply == m.ID {
					found = true
				}
			}
			if !found {
				items = append(items, briefing.Item{ID: briefing.Key("possible", a.Key, m.ID), Kind: "possible", Title: m.Subject, Message: m.ID, Detail: "Possible commitment · " + a.ID + " · " + m.From, At: m.At, Account: a.Key})
			}
		}
	}
	return items, nil
}
