# External tools in Breeze

Open **Settings → Connections** on the computer running Breeze. Nothing is connected by default. Choose a service to review access, sign in or disconnect. Use a real model for Chat and scheduled checks. Demo mode cannot run these tools.

## Connect a service

| Service | Setup | What Breeze can do |
| --- | --- | --- |
| Web search | Choose **Connect Web search**. The [Exa search server](https://exa.ai/docs/get-started/exa-mcp) receives search queries. No account key is required for this setup. | Search public sources. Keep private details out of the query. |
| Gmail | Use the Google steps below. Leave draft creation off to start with read access. | Search threads and read messages, threads and drafts. If enabled and available, [create a draft](https://developers.google.com/workspace/gmail/api/reference/mcp/tools_list/create_draft) after approval. Breeze has no send tool for Gmail. |
| Google Calendar | Sign in separately using the Google steps. | List calendars and events, and read event details. |
| GitHub | Enter a fine-grained token in Settings with read access to only the repositories you need, or use configured OAuth for public repositories. | Look up repositories, issues, pull requests and releases through the [read-only GitHub server](https://github.com/github/github-mcp-server/blob/main/docs/remote-server.md). |

Connections use a fixed list of [MCP](https://modelcontextprotocol.io/) endpoints and tools. A service may offer fewer tools depending on account permissions. Expand the connected row to see the account and actual available operations. To change accounts or draft access, disconnect and reconnect. You can have one account per service.

### Sign-in and storage

1. For Gmail, Calendar or GitHub, use [credential storage](guide.md#credential-storage) through macOS Keychain, Windows Credential Manager or Linux Secret Service with `secret-tool`. For a headless Unix service, set `BREEZE_CONNECTION_KEY_FILE` in the service environment to an absolute path to a private file containing 32 random **bytes**. Use mode `0600`, keep it separate from Breeze data and preserve it across restarts. Losing the key requires reconnecting. Public search needs neither.
2. For Google, follow [Quick setup for personal use](https://developers.google.com/workspace/guides/configure-mcp-servers). Enable the relevant Workspace APIs and MCP services. Choose a **Desktop app** OAuth client enabled for an AI-powered agent. Download its JSON and select it in the service row. This build ships without shared OAuth client credentials. Never paste the file, token or secret into Chat.
3. Choose **Start sign-in**. If needed, click **Continue with Google** or **Continue with GitHub**. Approve access in the system browser on the same computer within ten minutes. Check the account back in Breeze. If a service declines sign-in, expand its row for the problem.
4. Google requests account email and offline access. Gmail requests `gmail.readonly` and optionally `gmail.drafts.create`. Calendar requests `calendar.calendarlist.readonly` and `calendar.events.readonly`. Breeze uses Google's `/mcp/v1self` endpoints. [Google policy and endpoint limits](https://developers.google.com/workspace/guides/configure-mcp-servers) can restrict results or prevent drafts. Reconnect with read access only if drafts are unavailable.

Administrators can provide a private `~/.breeze/oauth-clients.json` file with either or both registrations below. This file contains plaintext application secrets. Use mode `0600` and a regular file under 16 KiB. For a web client or [GitHub OAuth app](https://docs.github.com/en/apps/oauth-apps/building-oauth-apps/authorizing-oauth-apps), register `http://127.0.0.1:8787/oauth/callback` with the actual daemon port. GitHub OAuth requests `read:user`. A private repository needs the separate token option.

```json
{
  "google": {"client_id": "YOUR_GOOGLE_CLIENT_ID", "client_secret": "YOUR_GOOGLE_CLIENT_SECRET"},
  "github": {"client_id": "YOUR_GITHUB_CLIENT_ID", "client_secret": "YOUR_GITHUB_CLIENT_SECRET"}
}
```

Breeze encrypts saved access tokens, refresh tokens and the associated OAuth client credentials in `connections.json`. Account labels, tool definitions, conversations and goal history are ordinary local records. Protect the whole data directory. Disconnect removes the saved account and cancels active requests where possible. It cannot undo a submitted action, erase previous results or revoke the provider's authorization. Revoke at the provider separately if needed. A goal's old grants stay invalid even after reconnecting.

## Use a connection

A connected service is available in main Chat. Use the control below the message box to narrow access or **Clear selection** before sending. Leaving Chat restores the default selection. A note conversation starts with no external tools. Removing a tool does not clear prior messages. The model receives the tool descriptions, inputs it generates and results. External services receive the arguments of calls made to them.

A goal needs its own grant. In Chat, ask for a [morning briefing](guide.md#reading-the-morning-briefing). Check the account, daily time, instructions and operations before approving. Or edit access in **Library → Goals**. Selecting a service's reads leaves write access unchanged. Daily checks require a successful read from each connected service granted for reading before they can report a verified result. This verifies access, not the completeness of a search.

A Gmail draft needs a separate decision every time. Look at the account, recipients, subject and entire message. Breeze requires a draft ID and a message ID from Gmail to confirm creation. If the result is uncertain, inspect Gmail Drafts before considering another request. A new approval can create another draft.

## Connect a custom local server

1. Install a trusted stdio server on the machine running `breezed`. Test its authentication with a low-risk account. Check which files, credentials, services and network destinations the program can access.
2. Add an entry to `~/.breeze/connectors.json` in the daemon's data directory. Keep this file private. Replace the example path, arguments and names with the actual ones supported by your server. Omit `read_only` to require approval for every call.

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

3. In **Settings → Connections → Custom MCP servers** choose **Discover tools**. This starts the program and reads its advertised tools. Check names, descriptions and permissions. Discovery alone gives the agent no access.
4. In **Chat → External tools**, select just the tools for the conversation. The selection clears when you leave Chat or switch conversations. A turn already submitted can continue. Use **Stop** to interrupt it. Data already sent may be retained in the conversation or by the provider.
5. For recurring work, ask Breeze to monitor something. The approval shows which tools the goal will keep. Manage them in **Library → Goals**. A goal can have a different selection from Chat. Demo, local-only and URL monitor goals cannot enable MCP tools.

## Understand a grant

- Treat `read_only` as your explicit authorization for unattended calls to those exact names. Verify the server and operation yourself. A read may disclose a query, access sensitive data or incur costs. The process inherits the daemon's account and environment. Breeze cannot confine what the executable does. The server's own read-only hints do not grant permission.
- Every other tool needs approval for one call. Check the server, tool, destination, account and complete arguments. Chat waits for your decision. A goal pauses and saves a proposal for **Today**. Editing a goal proposal invalidates its old approval. Denial sends no tool call.
- The selected model sees tool descriptions, input schemas and results. Goal reads record the server and tool name, time, request fingerprint and an excerpt and digest or an error. The full arguments of a proposed action and the returned text are stored locally. Check the destination after an ambiguous reply. A successful tool response alone may leave a reservation or purchase unconfirmed.
- **Refresh tools** discovers changes. A configuration or tool definition change invalidates the corresponding selection. **Disconnect** revokes the server's grants, including recurring access. Reconnecting requires fresh selection. Review affected goals and remove unavailable tools before resuming. Disconnecting cannot recall data or cancel a call already dispatched. Revoke service credentials separately at the provider.

## Compatibility and limits

For local stdio servers, each discovery or call gets a fresh process with a 45-second timeout. Breeze reads up to 16 pages and 256 tools per server, with a 2 MiB response budget per process. Choose up to 32 tools per chat or goal. Each call rechecks the live tool definition before dispatch. Tools must support JSON object arguments. Text responses are limited to 12,000 bytes. Use smaller queries for long results. `mcp-tools.json` is a generated local cache.

The built-in services use [Streamable HTTP](https://modelcontextprotocol.io/specification/2025-06-18/basic/transports), accepting JSON or event streams with a 4 MiB budget per exchange. Each call checks the current tool definition and grant. Changed definitions require reconnecting. Browser sign-in, refresh, coverage checks and draft receipts have [simulated provider tests](../internal/server/connections_test.go). A live-account pilot is still pending.

An existing entry with `"tool": "name"` stays a legacy connector for existing goals, with approval required for every call. Leave it intact for old records. To use discovery, add a separate entry with a unique ID and omit `tool`. The older fare inquiry flow only checks the status of existing requests after review.
