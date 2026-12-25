# Connections

Connect services in **Settings → Connections** on the computer that runs Breeze. Nothing is connected at first, and [web search](guide.md#web-search) works without it. The tools need a real model, not Demo.

| Service | What Breeze can do |
| --- | --- |
| Gmail | Search and read mail and drafts. If you turn drafts on, it can also write a draft after you approve it. It has no way to send. |
| Google Calendar | Read your calendars and events. |
| GitHub | Read repositories, issues, pull requests and releases. |

Set up [credential storage](guide.md#credential-storage) first. You can connect one account for each service.

## Gmail and Google Calendar

Breeze doesn't ship with a Google app of its own, so you make one for yourself:

1. Follow Google's [setup for personal use](https://developers.google.com/workspace/guides/configure-mcp-servers). Turn on the Gmail and Calendar APIs and their MCP services.
2. Create an OAuth client of the type **Desktop app**, enabled for an AI-powered agent, and download its JSON file.
3. In Breeze, choose the file in the row for Gmail or Calendar, then **Start sign-in**.
4. Approve access in the browser on the same computer within ten minutes. Then check that Breeze shows the right account.

Gmail and Calendar sign in separately. If Google refuses drafts for your account, connect again with reading only.

## GitHub

Create a fine-grained token with read access to only the repositories you need, and enter it in Settings. For public repositories, you can sign in with your own OAuth app instead, as below.

## Using a connection

A connected service is available in every chat. Choose the plug in the message box to narrow that for one chat. A chat that [keeps going](guide.md#chats-that-keep-going) uses what was selected when you last wrote there.

Reading happens without asking. For anything else, see [what needs your OK](guide.md#what-needs-your-ok). If Breeze can't tell whether a draft was saved, look in Gmail before asking again.

The model sees the results it reads, and they stay in the chat. **Disconnect** stops access from then on. To withdraw Breeze's permission at the service too, do that in your Google or GitHub account.

## Your own tools

Breeze can use any local [MCP](https://modelcontextprotocol.io/) server that talks over stdio. List it in `~/.breeze/connectors.json`, readable only by you:

```json
[
  {
    "id": "research",
    "description": "Search public sources",
    "command": "/absolute/path/to/search-server",
    "args": ["--stdio"],
    "read_only": ["lookup"]
  }
]
```

1. In **Settings → Connections → Custom MCP servers**, choose **Discover tools**. This starts the program but gives chats no access.
2. In a chat, choose the plug and select the tools. They stay selected until you leave the chat. A chat that keeps going keeps them.

Breeze runs the tools in `read_only` without asking, even while you're away, so check what they really do. It asks before every other tool. The program runs as your user account, and Breeze can't limit what it does.

If a tool's definition changes, choose **Refresh tools** and select it again. A call may take 45 seconds and return 12,000 bytes of text. A server can offer 256 tools, and a chat can use 32.

## Local calendar and mail files

If another program already syncs your calendar or mail to this computer, Breeze can show them in Today without any sign-in. Create `~/.breeze/accounts.json`, readable only by you:

```json
[
  {
    "id": "Personal",
    "calendar": "/absolute/path/to/personal.ics",
    "address": "you@example.org",
    "maildir": "/absolute/path/to/Maildir",
    "drafts": true
  }
]
```

Leave out `calendar`, or the three mail fields, if you don't need them. Then choose what to allow under **Settings → Local calendar and mail** and **Save access**.

- **Calendar:** one iCalendar file up to 4 MB. Common repeating events work. Breeze warns about ones it can't read.
- **Mail:** message headers from up to 1,000 files each in `new` and `cur`, and the text of plain messages. **Track reply** reminds you until the other person answers.
- **Drafts:** a reply you approve is saved in the mailbox's `.Drafts` folder. Nothing is sent, though your sync program may upload it.

To import a calendar file as tasks, or export a week of tasks, use **Library → Tasks → Week view**.

## Saving your OAuth apps

Instead of choosing a file for each sign-in, you can put your OAuth apps in `~/.breeze/oauth-clients.json` with mode `0600`:

```json
{
  "google": {"client_id": "YOUR_GOOGLE_CLIENT_ID", "client_secret": "YOUR_GOOGLE_CLIENT_SECRET"},
  "github": {"client_id": "YOUR_GITHUB_CLIENT_ID", "client_secret": "YOUR_GITHUB_CLIENT_SECRET"}
}
```

For a web client or a [GitHub OAuth app](https://docs.github.com/en/apps/oauth-apps/building-oauth-apps/authorizing-oauth-apps), register `http://127.0.0.1:8787/oauth/callback`, with your port if you changed it. This file is not encrypted.
