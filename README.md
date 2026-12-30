<p align="center"><img src="screenshots/animation/banner.webp" width="100%" alt="Capri running between four computers in a neon city at night, putting them to work"></p>

<h1 align="center">Capri</h1>

<p align="center"><b>Your friends' computers, working for you. With their permission.</b></p>

<p align="center">
<a href="#how-it-works">How it works</a> &nbsp;&nbsp; <a href="#capri-in-motion">See her move</a> &nbsp;&nbsp; <a href="TESTERS.md">Help test it</a> &nbsp;&nbsp; <a href="#is-it-safe-to-lend-my-computer">Is it safe?</a>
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

## How it works

1. **Open Capri** on your computer.
2. **On the other computer**, open the address Capri shows you, download Capri host and start it. It's a single file, and nothing gets installed.
3. **Press Allow** on that computer, then **Connect** on yours. They find each other on the same Wi-Fi.
4. **Tell Capri what you need**, like "render spin.blend, frames 1 to 40" or "train on my pictures of cats and dogs".
5. **The owner says yes**, and the finished files come back to your computer.

Connect more computers whenever you like. If one leaves in the middle of an animation, the others finish its frames.

**What you need:** Capri runs on Windows. The computers she borrows can be Windows PCs with nothing else on them, or [Macs and Linux computers](docs/setup-host.md) with Docker or Podman. An NVIDIA card speeds up training, but isn't required.

### Friends in another house

Turn on **Computers on other Wi-Fi** in Capri and sign in with your own free [Tailscale](https://tailscale.com) account. Connect the friend's computer once on the same Wi-Fi, and after that it works from anywhere. Your friend doesn't need an account, and your sign-in stays on your computer.

## Is it safe to lend my computer?

- Nothing runs until you say yes, and you choose how much memory, processor and time it gets.
- On Windows, work runs in a locked box that can't open your files or use the internet, unless you pick the weaker option yourself.
- **Stop everything** ends it at once, and a log shows everything that happened.

Only lend to, and borrow from, people you trust. No sandbox is perfect, and whoever owns a computer can see the work it does. The [security page](docs/threat-model.md) has the full details.

## Build it yourself

<details>
<summary>For developers: build the Windows installer from this code</summary>

You need Git Bash, `make`, Python 3.13 and Go (the version in `capri-host/go.mod` or newer).

```powershell
py -3.13 -m venv .venv
.venv\Scripts\pip install -e "capri-pi[dev]"
bash -c "make release"
.venv\Scripts\python capri-setup\build.py
```

This makes `dist\CapriSetup.exe`. Windows warns about it because it isn't signed.

| Folder | What it is |
|---|---|
| `capri-ui/` | Capri herself: her drawing, her moves and her city |
| `capri-pi/` | The app on your computer: messages, jobs, sharing work between computers |
| `capri-host/` | The app for the computers she borrows: permission, limits, the sandbox |
| `capri-app/`, `capri-setup/` | The Windows window and the installer |
| `capri-protocol/` | How the two apps [talk to each other](capri-protocol/PROTOCOL.md) |
| `eval/` | End-to-end tests and [how to run them](docs/evaluation.md) |

</details>

<sub>One built-in example trains on the UCI "Optical Recognition of Handwritten Digits" set (Alpaydin and Kaynak, CC BY 4.0), as packaged by scikit-learn.</sub>
