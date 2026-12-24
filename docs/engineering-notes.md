# Engineering ideas

## Malleability through optional text configuration

**Available now.** The agent can load [editable Markdown guides](guide.md#customize-the-agents-guidance). There is a light and a dark theme, and every colour is defined in `ui/src/index.css`. Broader customization, including your own themes and agent-edited settings, is deferred until a repeated need appears.

The useful idea from Omarchy is that a person and an agent can understand, customize and repair the same system through readable files. Breeze should ship with good defaults that work without setup. User changes could override just the relevant parts and survive upgrades.

Two examples illustrate the scope.

- “Make the app more coastal and colorful.” A small palette file could change the appearance across the app. Preview it against the same content, check readability and let the user undo it.
- “Review homes with me on Saturdays.” An explicitly shared note supplies the person’s criteria. A bundled Markdown skill describes how to compare options and explain what changed. The chat keeps going and handles timing. The same method could work for another person with different criteria.

Settings, manual edits and agent suggestions should converge on the same validated configuration. An agent could explain which preference caused a result, show the effect of a proposed change, ask before applying it and restore the last working version if needed.

Keep credentials, grants and execution history separate. A skill describes a method and cannot give itself permission to read a note or take an action. Existing [settings](../internal/config/config.go) can include secrets, and the [chat database](../internal/chats/chats.go) contains live state. Expose only the specific preferences needed for a change.
