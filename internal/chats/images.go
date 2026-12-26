package chats

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/lukemuz/luft"
)

// Only copy blocks when an image needs stripping. Model callers keep their
// original input, including on the turn in which the image was sent.
func displayBlocks(blocks []luft.ContentBlock) []luft.ContentBlock {
	var display []luft.ContentBlock
	for i, b := range blocks {
		if b.Type == luft.TypeImage && b.Source != "" {
			if display == nil {
				display = slices.Clone(blocks)
			}
			display[i].Source = ""
		}
	}
	return display
}

func cacheDisplay(ctx context.Context, q queryer, id string, blocks []luft.ContentBlock) {
	if data, err := json.Marshal(blocks); err == nil {
		_, _ = q.ExecContext(ctx, "INSERT OR IGNORE INTO display_content VALUES (?,?)", id, string(data))
	}
}

// ImageSource only addresses image blocks in user messages. Message IDs and
// block positions are immutable, even when a chat is edited or renamed.
func (s *Store) ImageSource(ctx context.Context, id string, block int) (string, error) {
	path := fmt.Sprintf("$[%d]", block)
	var source string
	err := s.db.QueryRowContext(ctx, `SELECT json_extract(content, ?) FROM messages
		WHERE id = ? AND role = ? AND json_extract(content, ?) = ?`,
		path+".source", id, luft.RoleUser, path+".type", luft.TypeImage).Scan(&source)
	return source, err
}

func (s *Store) Thumbnail(ctx context.Context, id string, block int) ([]byte, error) {
	var data []byte
	err := s.db.QueryRowContext(ctx, "SELECT data FROM thumbnails WHERE message = ? AND block = ?", id, block).Scan(&data)
	return data, err
}

func (s *Store) CacheThumbnail(ctx context.Context, id string, block int, data []byte) {
	_, _ = s.db.ExecContext(ctx, "INSERT OR IGNORE INTO thumbnails VALUES (?,?,?)", id, block, data)
}
