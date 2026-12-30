<p align="center"><img src="screenshots/animation/banner.webp" width="100%" alt="Capri running between four computers in a neon city at night, putting them to work"></p>

<h1 align="center">Capri</h1>

<p align="center"><b>Your friends' computers, working for you. With their permission.</b></p>

<p align="center">
<a href="#run-capri-on-windows">Run it</a> &nbsp;&nbsp; <a href="#capri-in-motion">See her move</a> &nbsp;&nbsp; <a href="TESTERS.md">Help test it</a> &nbsp;&nbsp; <a href="docs/threat-model.md">How it stays safe</a>
</p>

Your laptop is too slow for that render or that training run, and a friend has a gaming PC doing nothing. Tell Capri what you need. She asks the computer's owner, sends the work over, runs it in a sandbox, and brings the results back to you.

- **Render Blender scenes**, one picture or a whole animation.
- **Train a model on your own pictures.**
- **Run Python programs**, once or hundreds of times.
- **Use several computers at once.** She gives each one as much as it can handle.

<p align="center"><img src="screenshots/several-computers.png" width="100%" alt="Capri rendering forty frames on several computers, with each one's share"></p>

<table><tr>
<td width="50%"><img src="screenshots/asking-permission.png" alt="The page where a computer's owner sees what Capri wants and sets limits"></td>
<td><h3>The owner always decides</h3>
Every request shows what Capri wants, how much of the computer it uses and when it ends. Unless they choose otherwise, work runs without internet and can't open their files. They can stop everything with one button, or set rules once so work starts by itself.</td>
</tr></table>

> **Early build.** Everything here has run on one Windows laptop, not yet between two physical computers.

## Capri in motion

What she does on screen is what is really happening with your work.

<table>
<tr><td align="center"><img src="screenshots/animation/move-listening.webp" width="200" alt="Capri: listening to you"><br>Listening to you</td><td align="center"><img src="screenshots/animation/move-thinking.webp" width="200" alt="Capri: planning the job"><br>Planning the job</td><td align="center"><img src="screenshots/animation/move-asking.webp" width="200" alt="Capri: asking permission"><br>Asking permission</td><td align="center"><img src="screenshots/animation/move-working.webp" width="200" alt="Capri: working"><br>Working</td></tr>
<tr><td align="center"><img src="screenshots/animation/move-success.webp" width="200" alt="Capri: done"><br>Done</td><td align="center"><img src="screenshots/animation/move-dancing.webp" width="200" alt="Capri: between jobs"><br>Between jobs</td><td align="center"><img src="screenshots/animation/move-hello.webp" width="200" alt="Capri: saying hello"><br>Saying hello</td><td align="center"><img src="screenshots/animation/move-sleeping.webp" width="200" alt="Capri: nothing to do"><br>Nothing to do</td></tr>
</table>

She is drawn and animated in code, with no video files or 3D engine. `capri-ui/capri.js` holds the character and her moves, and `capri-ui/world.js` holds the city, the computers and how she moves between them. Clone this repository and open `capri-ui/preview.html` in a browser to play with her.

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

There is no ready-made installer here yet, so build it once. (Capri host, the part for the other computer, is built automatically: sign in to GitHub, open the latest run under **Actions** and look under **Artifacts**.) You need Go (the version in `capri-host/go.mod` or newer) and Python 3.13.

```powershell
py -3.13 -m venv .venv
.venv\Scripts\pip install -e "capri-pi[dev]"
bash -c "make release"
.venv\Scripts\python capri-setup\build.py
```

`make release` needs `make` and a Unix-style shell, such as Git Bash. The last line writes `dist\CapriSetup.exe`. [TESTERS.md](TESTERS.md) explains how to connect a second computer, set rules, use another Wi-Fi and train on an NVIDIA card.

On the other computer nobody needs Docker or an installer: Capri host is one file. On Windows, jobs run in a safety box built on AppContainer, which keeps them away from the owner's files and the network. Blender or the training kit (Python and PyTorch, with an NVIDIA version) is downloaded only after the owner ticks it.

### Tailscale uses your own account

Reaching a computer on another Wi-Fi is off until you turn it on, and then **you sign in with your own Tailscale account**. This project contains no account, key or shared network. The sign-in is saved only on your computer, in `.capri/tailscale` in your user folder, which is outside this repository. Someone who lends you a computer never signs in: their computer joins your network after you approve it, and they can leave at any time.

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
