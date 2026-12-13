# LimaClip

A small clipboard sync app for macOS and Linux. The same app runs on both
machines and acts as both a read-only WebSocket server and a pulling client.

- Pull model: a client asks the peer for its clipboard and writes it into the
  local clipboard, so normal paste works.
- Auto-pull every 30 seconds, plus a **Sync** button.
- The whole UI is one small floating button: green when a sync worked, red
  when it failed. Error details go to the log only.
- Runs in the background as a service: start it and the button appears, stop
  it and the button goes away.
- Text only, maximum **1 MiB**. Larger text is ignored.
- The local fingerprint of the last applied remote text prevents needless
  overwrites and ping-pong.
- Clipboard contents are never logged or shown.

## Quick start

Do steps 1–4 once on each machine (the Mac and the Linux PC). After that, only
the start and stop commands are needed. Details for each step are in the
sections below.

**1. Build**

```sh
wails3 build                  # creates bin/limaclip
```

**2. Create the config**

```sh
openssl rand -hex 32          # run once; use the same token on both machines
mkdir -p ~/.config/limaclip
nano ~/.config/limaclip/config.json
```

```json
{
  "listen_port": 8787,
  "peer_host": "OTHER-MACHINE-IP",
  "peer_port": 8787,
  "token": "the-token-from-above"
}
```

Find a machine's IP with `ipconfig getifaddr en0` (macOS) or `ip -4 addr`
(Linux).

**3. Install the service**

```sh
service/install.sh
```

**4. Start, stop, and read errors**

| | macOS | Linux |
|---|---|---|
| start | `launchctl kickstart gui/$(id -u)/com.limaclip` | `systemctl --user start limaclip` |
| stop | `launchctl kill TERM gui/$(id -u)/com.limaclip` | `systemctl --user stop limaclip` |
| errors | `tail -f ~/Library/Logs/limaclip.log` | `journalctl --user -u limaclip -f` |

After you start it, the Sync button appears. Drag it by the dotted grip to move
it. Click it: green means the sync worked, red means it failed, so check the
log.

- On first start macOS may ask to allow incoming connections: allow it. On
  Linux, open TCP port 8787 in the firewall if needed.
- After a rebuild there is no need to reinstall: stop the service and start it
  again.
- Quick test without the service: `./bin/limaclip` prints errors in the
  terminal; Ctrl+C stops it.

## How it works

```
Machine A (same app)                          Machine B (same app)
+--------------------------+                  +--------------------------+
| read-only WS server      | <--- get -----   | client (pull every 30s)  |
| reads its own clipboard  | --- text --->    | writes its own clipboard |
+--------------------------+                  +--------------------------+
```

- The server only answers `get` requests. It never writes to its own clipboard
  because of incoming data.
- The client presents a shared bearer token. The server compares it in constant
  time and rejects the connection without it.
- The client keeps one WebSocket connection, uses short dial/read/write
  timeouts, and backs off after failures.

## Requirements

- Go 1.26 or newer.
- Node.js 22+ and npm (the Wails frontend uses Vite).
- Wails v3 CLI (tested with **v3.0.0**):
  ```sh
  go install github.com/wailsapp/wails/v3/cmd/wails3@v3.0.0
  ```
- **macOS:** Xcode Command Line Tools (`xcode-select --install`).
- **CachyOS / Arch Linux:** Wails v3 uses GTK4 + WebKitGTK 6.0:
  ```sh
  sudo pacman -S base-devel gtk4 webkitgtk-6.0 nodejs npm
  ```
- **Clipboard tools** (runtime):
  - macOS: `pbpaste` / `pbcopy` are built in.
  - Linux Wayland (KDE): `sudo pacman -S wl-clipboard`
  - Linux X11: `sudo pacman -S xclip` (or `xsel`)

If a clipboard tool is missing, the app still starts (the button turns red on
sync) and the log says which package to install. It does not crash.

## Build and run

```sh
# From the project root
wails3 build          # builds bin/limaclip, runs bindings + frontend build
go test ./internal/...
```

For a quick test without the service, run `./bin/limaclip` in a terminal. The
log then prints in that terminal, and Ctrl+C stops it. For everyday use, run it
as a service (below).

For development with hot reload:

```sh
wails3 dev
```

`wails3 build` installs frontend npm dependencies, regenerates the Go-to-JS
bindings, builds the frontend, and then builds the Go binary. Build on each
target machine (macOS builds the macOS app, Linux builds the Linux app) because
the native webview is linked at build time.

## The window

```
+-----------------+
| ::  [  Sync  ]  |     about 116 x 44 px
+-----------------+
```

- **No title bar:** no minimise, maximise or close buttons.
- **Always on top:** it stays above every other app, on every desktop/Space and
  over full-screen apps (macOS). On KDE Wayland see the note under
  *Behavior notes*.
- **Movable:** drag it by the dotted grip `::` or the dark edge to put it
  anywhere. Dragging the button itself does not move the window, so a click
  always syncs.
- **No Dock icon or menu bar (macOS):** it cannot be quit by accident. It goes
  away only when the service is stopped.

The button:

| Color | Meaning |
|---|---|
| gray | not clicked yet |
| dimmed | sync in progress (clicks are ignored) |
| green | the last click synced without error |
| red | the last click failed; read the log for the reason |

The color stays until the next click. The 30-second auto-pull keeps running in
the background but does not change the color; its failures still go to the
log.

## Run as a service

The app is meant to run in the background, started and stopped like a
service. While it runs, the Sync button is on screen; stopping the service
removes it. Install once after building:

```sh
service/install.sh            # uses bin/limaclip; pass another path if needed
```

| | macOS (launchd) | Linux (systemd user unit) |
|---|---|---|
| start | `launchctl kickstart gui/$(id -u)/com.limaclip` | `systemctl --user start limaclip` |
| stop | `launchctl kill TERM gui/$(id -u)/com.limaclip` | `systemctl --user stop limaclip` |
| errors | `tail -f ~/Library/Logs/limaclip.log` | `journalctl --user -u limaclip -f` |

It does not start at login. To make it start at login, set `RunAtLoad` to
`true` in `~/Library/LaunchAgents/com.limaclip.plist` (macOS), or run
`systemctl --user enable limaclip` (Linux).

### The log

The log is the only place error details appear. It lists config, clipboard and
server problems at startup, plus every sync failure. The same failure repeated (for example, peer offline on each
30-second pull) is logged once, with a `sync ok again` line when it clears.
Clipboard text is never logged.

## Configuration

Both machines use the same format. Create the file at:

- `$XDG_CONFIG_HOME/limaclip/config.json` if `XDG_CONFIG_HOME` is set, otherwise
- `~/.config/limaclip/config.json` (on macOS too).

Generate a token once and copy the same value to both machines:

```sh
openssl rand -hex 32
mkdir -p ~/.config/limaclip
```

Example (Mac points at the Linux PC; Linux points at the Mac):

```json
{
  "listen_port": 8787,
  "peer_host": "192.168.1.42",
  "peer_port": 8787,
  "token": "paste-the-same-long-random-token-here"
}
```

- `listen_port`: local read-only server port. It listens on all interfaces.
- `peer_host` / `peer_port`: the other machine's LAN/Wi-Fi address and port.
- `token`: shared secret; never hardcode it in the source.
- The app writes `~/.config/limaclip/state.json` (mode 0600) to remember the
  last applied fingerprint across restarts.

Find the peer address with `ipconfig getifaddr en0` on macOS or
`ip -4 addr` on Linux. Allow TCP port 8787 through the Linux firewall if needed
(for example, in KDE's firewall settings or with `ufw`/`firewalld`). macOS may
show a firewall prompt the first time the app listens; allow incoming
connections.

## Behavior notes

- **No-overwrite rule:** the app stores a SHA-256 of the last remote text it
  applied. A pull only writes locally when the remote fingerprint differs. This
  keeps a new local copy from being replaced by an unchanged remote clipboard.
- The state is persisted, so restarting the app does not immediately re-apply
  the same remote text.
- If both machines copy new text at the same time, the later pull wins; that is
  inherent to a two-way pull model.
- The 1 MiB limit is checked on both sides. The WebSocket read limit is larger
  only because JSON escaping can expand the wire message.
- After a failed connection the client backs off (1s, 2s, ... up to 30s). The
  normal 30-second tick also retries automatically, and offline failures are
  quiet (logged once, never as a popup).
- **Always on top:** requested on all platforms. KDE on Wayland may ignore it.
  The window has no title bar, so on Wayland add a KDE Window Rule for
  `limaclip` with **Keep above other windows: Force** (System Settings →
  Window Management → Window Rules). The log notes when Wayland is detected.

## Security

Transport is plain `ws://` on your LAN. The token authenticates peers and
blocks casual misuse, but it does **not** encrypt clipboard text. Do not expose
the port to the internet; keep the token long and random. The server is
read-only by design, but anyone with the token can read the clipboard served by
that machine.

## Manual test checklist

Prepare both machines with matching tokens, correct `peer_host`/`peer_port`,
the service running on both, and the port allowed through the firewall.

**macOS**

1. `printf 'mac-local' | pbcopy` then `pbpaste` returns `mac-local`.
2. Copy `from mac` in any app. On Linux press **Sync**; paste there.
3. Focus another app so LimaClip is not focused. On Linux pull from the Mac;
   confirm the background read works.
4. Confirm the window stays above other windows, including full-screen apps,
   has no title bar buttons, and can be dragged by its grip.
5. Stop the service; the button disappears.

**Linux / CachyOS (Wayland + KDE)**

1. `sudo pacman -S wl-clipboard`, then:
   ```sh
   printf 'wayland-local' | wl-copy
   wl-paste --no-newline
   ```
2. Copy `from linux` in any app. On the Mac press **Sync**; paste there.
3. Focus another app (LimaClip unfocused). On the Mac pull from Linux; confirm
   the background read works.
4. If the window does not stay above others, confirm the log notes Wayland
   and add the KDE Window Rule described above.

**Both machines**

1. Start both services. Each shows the Sync button; each log says the server
   is listening.
2. Copy `auto-test` on one machine. Wait 30 seconds without pressing anything;
   paste on the other. Auto-pull works.
3. No-overwrite: leave the peer clipboard unchanged, copy `keep me` locally,
   then press **Sync** on that machine. The local clipboard still contains
   `keep me`; the button turns green.
4. Oversize: copy more than 1 MiB of text on one machine (for example
   `head -c 1100000 /dev/zero | tr '\0' a | pbcopy`, or the same piped to
   `wl-copy`). Press **Sync** on the other. The button turns green (the
   oversize text is skipped, not an error) and the local clipboard is unchanged.
5. Wrong token: temporarily change one token. **Sync** turns red and the log
   shows a rejected token (HTTP 401). Restore the token.
6. Peer offline: stop the peer service, press **Sync**. The button turns red,
   the log shows the connection error, and the app keeps running. Restart the
   peer; the next auto-pull reconnects and the log says `sync ok again`.
7. Missing clipboard tool: on a test Linux session without `wl-clipboard`, the
   log shows the `pacman -S wl-clipboard` message and the app does not crash.
8. Privacy: copy a unique secret, exercise syncing, and confirm the secret
   does not appear in the log.
