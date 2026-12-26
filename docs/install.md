# Install Breeze Desktop

Breeze runs on your computer and opens in your browser. The desktop app includes both the server and the web interface. You can try it without a model account.

## Build from source

Install [Git](https://git-scm.com/downloads), [Go 1.26 or newer](https://go.dev/dl/) and [Node.js 22.6 or newer](https://nodejs.org/) with npm. Open a new terminal or PowerShell window after installing them.

On Arch or Omarchy, you can get the tools and the browser launcher together.

```sh
sudo pacman -S --needed git go nodejs npm xdg-utils
```

Clone Breeze and run setup as your regular user.

```sh
git clone https://github.com/lukemuz/breeze.git
cd breeze
node setup.mjs
```

Already have the source? Run just `node setup.mjs` in the folder containing `go.mod`. This also works with **Code → Download ZIP** on GitHub after you extract it. Setup downloads dependencies, builds the interface and puts the app in `bin`. The first build can take a few minutes.

## Open Breeze

| System | Run from the repository | Or use your file manager |
| --- | --- | --- |
| Linux | `./bin/Breeze` | Open `bin/Breeze` as an executable. |
| macOS | `open bin/Breeze.app` | Open **Breeze** in `bin` or copy the app to Applications. |
| Windows | `.\bin\Breeze.exe` in PowerShell | Double-click **Breeze.exe** in `bin`. |

1. Your default browser opens and signs you in on this computer.
2. On **Welcome to Breeze**, choose **Try the demo without an account** to [try the examples](#try-the-demo). For real answers, [choose a model](../README.md#choose-a-model) on the welcome screen or later in **Settings → Model**.
3. For access from another device, follow [the phone setup](../README.md#on-your-phone). Keep the computer awake and Breeze running.

Open the same app again to return to Breeze. You only need to rebuild when updating. Closing the browser tab leaves the host running. If you launched it from a Linux terminal, leave that terminal open. **Settings → Quit Breeze** stops the host and disconnects phones until you reopen it.

## Try the demo

Choose an example below the message box, then press **Send**. Start a **New chat** to try another. The replies are scripted, and the changes are saved on your computer.

- **Packing list** creates a checklist for a train trip. Check off an item, then ask “What’s due today?” to see the remaining tasks. You can edit the list in **Library**.
- **Memory** saves a preference for direct trains in **About me**. Choose **Undo** under the reply to remove it. This example is available outside folders.
- **Reminder** schedules a one-time reminder to pack a phone charger. Keep Breeze running for five minutes, or open the bar above the chat and choose **Check now**. Choose **Stop** to cancel.

## Update

Quit Breeze, then run these commands in the folder you cloned.

```sh
git pull --ff-only
node setup.mjs
```

If you used a source ZIP, extract a fresh copy and run `node setup.mjs` there. If you moved the app elsewhere, replace that copy with the new one from `bin`. [Open Breeze](#open-breeze) as usual.

Your [chats and settings](../README.md#your-data) live in `~/.breeze` in your home folder. The default desktop workspace is `~/Breeze`. Updating or deleting the app leaves both folders in place. To back up, quit Breeze and copy those folders and any linked directories.

## Troubleshooting

- **A command is missing.** Check `git --version`, `go version`, `node --version` and `npm --version` in a new terminal. If Node can't find `setup.mjs`, check that you're in the repository root.
- **The browser didn't open.** On Linux, check that `xdg-open` is installed and you have a default browser. With Breeze running, open [127.0.0.1:8787](http://127.0.0.1:8787). If asked, paste the contents of `~/.breeze/token` (Windows `%USERPROFILE%\.breeze\token`) into Breeze on this computer. Keep that token private.
- **The address is busy.** Breeze Desktop uses `127.0.0.1:8787`. Stop any other program using that port, including `make dev` or the Linux service below. Run only one host per data folder.
- **Sign-ins or keys won't save.** Unlock Keychain on macOS, Credential Manager on Windows or a Secret Service keyring on Linux. See [credential storage](guide.md#credential-storage) for headless Linux.
- **PDFs have no text.** Install the optional `pdftotext` utility (`poppler` on Arch) and reopen Breeze.

## Linux service

For a host that starts at login, use the systemd user service in place of Breeze Desktop. Install Make and quit Breeze first. From the repository, run the following as your regular user.

```sh
make install-service
systemctl --user daemon-reload
systemctl --user enable --now breezed.service
```

Open [127.0.0.1:8787](http://127.0.0.1:8787) and sign in with the token in `~/.breeze/token` if prompted. The service uses the same data as Breeze Desktop. On a fresh setup, choose a model or **Try Demo** in **Settings → Model**.

To start before login, run `loginctl enable-linger`. Saved sign-ins may need the keyring unlocked. To view logs, run `journalctl --user -u breezed -f`.

To update the service, run these commands from the repository.

```sh
git pull --ff-only
make install-service
systemctl --user daemon-reload
systemctl --user restart breezed.service
```

To switch back to Breeze Desktop, run `systemctl --user disable --now breezed.service` first.

## Packaging

With Make, `make desktop` builds a bare executable in `bin`. On Linux or macOS with zip and tar, `make packages VERSION=v0.1.0` builds x64 and arm64 archives for Linux, macOS and Windows plus `SHA256SUMS` under `bin/packages/v0.1.0`.

The [desktop workflow](../.github/workflows/desktop.yml) builds the archives on pull requests and manual runs. Pushing a version tag creates a draft release for review. The archives are unsigned, so macOS or Windows may block a downloaded copy.
