# Capri

![Capri at work in her night city](screenshots/animation/capri-work.webp)

Capri borrows other people's computers, with their permission, for work that is too heavy for yours: rendering Blender scenes, training models on your pictures, and running Python programs. She lives on your own computer and keeps her memory, task queue and saves there. When another computer connects, its owner approves each request or sets rules once. Capri then sends the work over, runs it in a sandbox, shares it between several computers when that is faster, and brings the results back.

![Several computers rendering one animation](screenshots/several-computers.png)

**Early build.** Everything here has run on one Windows laptop, not yet between two physical computers. See [what has been tested](#what-works-and-what-hasnt-been-tested).

## Capri in motion

![Capri celebrating](screenshots/animation/capri-hello.webp)

She is drawn and animated in code, with no video files or 3D engine. `capri-ui/capri.js` holds the character and her moves, and `capri-ui/world.js` holds the city, the computers and how she moves between them. Clone this repository and open `capri-ui/preview.html` in a browser to play every state: idle, plugged in, listening, thinking, asking permission, working, training, done, confused and sleeping.

## What is in here

| Folder | What it is |
|---|---|
| `capri-pi/` | The agent (Python). Queue, memory, planner, model providers, saves, web page, `capri` command. |
| `capri-host/` | The companion app (Go). Consent screen, sandbox, limits, audit log, stop button. |
| `capri-protocol/` | The message contract, JSON Schema, and test cases both sides run. |
| `capri-app/`, `capri-setup/` | The Windows app window and the installer (Go). |
| `capri-ui/` | The animated `<capri-character>` status figure both apps show (`capri.js`). |
| `eval/` | End-to-end tests with real processes and containers, plus benchmarks. |
| `docs/` | Setup for the [Pi](docs/setup-pi.md) and for [Linux, macOS and Windows](docs/setup-host.md), the [threat model](docs/threat-model.md), a [demo script](docs/demo.md) and the [evaluation plan](docs/evaluation.md). |

## Run Capri on Windows

There is no ready-made download here yet, so build it once. You need Go (the version in `capri-host/go.mod` or newer) and Python 3.13.

```powershell
py -3.13 -m venv .venv
.venv\Scripts\pip install -e "capri-pi[dev]"
bash -c "make release"
.venv\Scripts\python capri-setup\build.py
```

`make release` needs `make` and a Unix-style shell, such as Git Bash. The last line writes `dist\CapriSetup.exe`. [TESTERS.md](TESTERS.md) explains how to connect a second computer, set rules, use another Wi-Fi and train on an NVIDIA card.

![The other computer's owner decides](screenshots/asking-permission.png)

On the other computer nobody needs Docker or an installer: Capri host is one file. On Windows, jobs run in a safety box built on AppContainer, which keeps them away from the owner's files and the network. Blender or the training kit (Python and PyTorch, with an NVIDIA version) is downloaded only after the owner ticks it.

### Tailscale uses your own account

Reaching a computer on another Wi-Fi is off until you turn it on, and then **you sign in with your own Tailscale account**. This project contains no account, key or shared network. The sign-in is saved only on your computer, in `.capri/tailscale` in your user folder, which is outside this repository. Someone who lends you a computer never signs in: their computer joins your network after you approve it, and they can leave at any time.

## What works and what hasn't been tested

Last updated 2026-12-29, version 0.9.0. "Tested" means it ran, not that it should run.

| | |
|---|---|
| Pairing, permission, sending work and results | Tested on one Windows laptop |
| Blender renders, training on the processor and Python programs in the Windows safety box | Tested on one Windows laptop |
| Sharing work between several computers | Tested with several hosts on one laptop |
| Standing rules, so jobs start without a click | Tested |
| Another Wi-Fi, through Tailscale | Signing in tested; **not tried between two places** |
| Training on an NVIDIA card in the safety box | Built; the kit installs and falls back to the processor. **Never run on a real card** |
| AMD and Intel cards | Render only, **not tried on a real AMD card** |
| Two physical computers, or a cable between them | **Untested** |
| Linux host with Docker | Tested on arm64 with an earlier version |
| macOS host | Compiles, **never run** |
| Raspberry Pi 5 as Capri's home | Tested on 64-bit ARM Linux with an earlier version, not on a real Pi |
| Continuing a coding project with a small local model | **Unreliable** |

## Try it without a Pi

Both halves run on one Linux computer with Docker, Go 1.25+ and Python 3.11+.

```bash
pip install ./capri-pi[dev]
make build
capri serve --bind 127.0.0.1 --no-mdns &          # the agent
./dist/capri-host -no-tray                        # opens the consent page
```

Type `127.0.0.1` under Connect on the consent page (it will pop up **Do you want to connect?** automatically), then:

```bash
capri pair                  # compare the six digits and confirm
capri train --where host    # approve it on the consent page
```

`make test` runs the unit tests and `make e2e` the full set (about 4 minutes, needs Docker; the training tests need the `capri/ml:1` image, see [evaluation](docs/evaluation.md)).

## Limits you should know about

- **The host can see the work.** Whoever owns the computer can read any task, file or model weights processed on it. Capri sends each host only what the current task needs, and private notes never go to a host's language model unless you mark them shareable.
- **The Windows safety box is not a perfect wall either.** It relies on Windows itself having no flaw that lets a job out.
- **A container is not a perfect wall.** It is a strong default, but a flaw in the kernel or in Docker could break it. Docker itself runs with high privileges on most Linux systems.
- **The fallback tier does not protect the owner's files.** It exists for computers without Docker or Podman, has to be ticked by hand with a warning, and is labelled everywhere. One test proves that it can read files, so nobody forgets.
- **Direct-cable auto-confirm uses `169.254.x.x`.** Capri assumes a `169.254.x.x` link-local peer address is a direct cable and skips clicking **Connect** on your side. A routerless Wi-Fi/LAN that falls back to `169.254.x.x` also hits this rule, allowing a host on that network to connect with only its own **Allow** click.
- **The disk limit is checked every 2 seconds**, so a fast job can briefly go over it.
- **Someone who steals the Pi gets its contents.** The key and memory are protected by file permissions, not encryption.
- **One training run stays on one computer.** Several computers try different settings instead.
- **The programs aren't signed**, so Windows and macOS warn about them.

More detail is in the [threat model](docs/threat-model.md).

## Design choices that differ from the first brief

- **The host dials the Pi**, not the other way round. The host app never opens a port, so Windows shows no firewall prompt and needs no admin. Discovery is reversed to match: the Pi announces itself and the host looks for it.
- **Go for the host app**, because one command builds a single file for every OS, and TLS, tar and HTTP are in its standard library. The consent screen is a web page served only to the same computer, so no browser engine has to be bundled.

The digit images used for training are the UCI "Optical Recognition of Handwritten Digits" set (Alpaydin and Kaynak, CC BY 4.0), as packaged by scikit-learn.
