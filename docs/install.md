# Get Breeze

Choose your computer on the [downloads page](https://github.com/lukemuz/breeze/releases/latest). The desktop app includes the server and web interface. You need a browser. Model accounts are optional for the demo. To save API keys or sign-ins, unlock your desktop keyring. On Linux you need a running Secret Service. PDF text extraction uses the optional `pdftotext` utility.

| Computer | Download | Open |
| --- | --- | --- |
| Mac with Apple silicon | Breeze-macOS-arm64.zip | Unzip, drag Breeze to Applications and open it. |
| Intel Mac | Breeze-macOS-x64.zip | Same steps as Apple silicon. |
| Windows | Breeze-windows-x64.zip | Extract all, move Breeze.exe to a permanent folder and open it. Choose arm64 for Windows on Arm. |
| Linux | Breeze-linux-x64.tar.gz | Extract and run Breeze. Choose arm64 for ARM computers. |

Preview builds are unsigned. macOS and Windows may warn or block them. Verify the source and SHA256SUMS before opening. Follow your computer’s security policy.

1. Open Breeze. Your default browser signs in on this computer.
2. Try the scripted demo or choose your model. Switch later in Settings.
3. Start a chat, or use Library to pick a folder. Your existing files stay in place.
4. For mobile access, open Settings on your computer and follow [the phone setup](../README.md#on-your-phone). Leave the computer awake and connected.

Closing the tab leaves Breeze running. Open the app again to return. **Settings → Quit Breeze** stops the host and disconnects paired devices. To update, quit and replace only the app with the latest download. Settings and chats stay in `~/.breeze` in your home folder. The default workspace is `~/Breeze`. Removing the app keeps both folders.

Breeze Desktop listens on `127.0.0.1:8787`. If that address is busy, quit the other host before launching. For an existing user login service, the `-background` flag starts the desktop host without opening a browser. Run only one host per data folder.

## Packaging a preview

With the [source prerequisites](../README.md#build-from-source), run `make desktop` for `bin/Breeze` or `bin/Breeze.exe`. On Linux or macOS, `make packages VERSION=v0.1.0` also needs zip and tar. It creates six archives and SHA256SUMS under `bin/packages/v0.1.0`. To test a Linux build with Chromium, run `npm --prefix ui run test:install` after `make desktop`.

The Breeze Desktop workflow produces the same archives on pull requests or manual runs. Pushing a version tag like `v0.1.0` creates a draft release. Review and test before publishing.
