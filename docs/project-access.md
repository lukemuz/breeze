# Using linked folders with Claude Code and Antigravity

Link `~/Projects` once with **Add existing folder**. Try “Can you see my Projects folder?” in an existing general chat. Then ask which projects are inside. Breeze supplies the link on the next message, even if an earlier answer said the agent had no file access.

## Choose where to work

| Chat | What Breeze supplies | Where the agent starts |
| --- | --- | --- |
| General with linked directories | Top-level Library names and paths | A separate chat directory for browsing |
| Linked folder with **Run installed agents here** off | That folder’s name and path | A separate chat directory for browsing |
| Project with **Run installed agents here** on | Just that project’s link and folder breadcrumb | The selected directory on disk |
| No link in scope | Conversation text and explicitly shared material | A separate chat directory with filesystem tools disabled |

To work on `Projects/breeze`, choose **Work here** beside **breeze**, then **New chat** in that project. Only the selected project becomes an agent workspace. No sibling repository is added. If you linked a repository directly, turn on **Run installed agents here** on its folder page. Choose directories you trust.

Breeze sends the names and paths shown above. The agent can use its own tools to inspect files on demand. In browsing chats Claude Code has read and search tools. Antigravity starts in plan mode with **Ask me** and uses its native auto mode with **Approve for me**. The working directory is a starting point. Native permissions determine access outside it, including whether a particular action needs confirmation. File preview limits in the Breeze browser do not restrict a CLI’s own tools.

## Choose who reviews actions

Use the permission selector above the message box. The choice applies to messages sent from this window for the selected chat and agent. New chats and page reloads start with **Ask me**.

- **Ask me** uses Claude Code’s manual mode or Antigravity’s default mode in a project. The agent can perform actions its policy already allows.
- **Approve for me** selects the agent’s own auto mode. Its policy can approve, block or escalate an action. This can include edits and commands. Breeze never automatically answers a prompt on your behalf.
- When the agent asks, review the tool and arguments in the chat. **Allow once** applies to this request. **Don’t allow** declines it. Stopping the chat cancels a pending request.

Switching permission mode starts a fresh CLI session with the current chat history. Closing a project hides it from the sidebar. Unlinking a directory removes its linked paths and stops affected agent turns. Earlier messages, CLI history and changes already made on disk can remain. Separate background coding jobs have their own approval settings.
