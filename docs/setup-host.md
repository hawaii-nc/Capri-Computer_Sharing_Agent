# Set up a host computer

The host app is one file. It needs no admin rights, installs nothing, and doesn't start with the computer.

Get it from the repo's Actions page (open the latest run, then Artifacts), or build it with `make release`.

**On Windows you need nothing else.** Blender renders, training and Python programs run in Capri's safety box, part of Windows. A container engine is only needed for coding projects and jobs that use the internet.

On Linux and macOS you also want a container engine, because that is what keeps jobs away from your files.

| | Linux | Windows 10/11 | macOS |
|---|---|---|---|
| Container engine | Docker Engine or Podman | Docker Desktop with WSL 2, in Linux containers mode | Docker Desktop, or Podman Desktop |
| GPU for jobs | NVIDIA, with the NVIDIA Container Toolkit | NVIDIA, through Docker Desktop and WSL 2 | None. Containers on a Mac can't reach its GPU, so training uses the CPU. |
| Driver for the USB cable | Built in | Raspberry Pi's RNDIS driver (admin, once), from the `rpi-usb-gadget` project | Built in |
| Containers tested so far | Yes, arm64 with Docker | **No** | **No** |

## Start it

**Linux:** `chmod +x capri-host-linux-amd64 && ./capri-host-linux-amd64`. The tray icon needs a desktop that shows tray icons; on plain GNOME that takes an extension. Without one, use the link it prints.

**Windows:** double-click `capri-host-windows-amd64.exe`. It isn't signed, so SmartScreen will warn you. That warning is right to be careful: only run a copy you built or that came from your own repo's Actions page.

**macOS:** it isn't signed or notarised, so macOS blocks a downloaded copy. Building it yourself avoids that: `cd capri-host && go build && ./host`. Builds made on another OS have no menu-bar icon.

The consent page opens in your browser. It is served only to your own computer.

## What you'll be asked

1. **Pair.** Compare six digits, once.
2. **Allow.** Each request shows what Capri wants and why. Lower any number, untick anything. Nothing is ticked that adds risk: internet access, downloads and weaker isolation all start off.
3. **Review.** For coding tasks you see the changes first. Your folder only changes if you press "Put these changes in my folder", and the old versions are kept in the app's `backups` folder.

The first job may ask to download an image: about 150 MB for plain Python. The PyTorch one is much larger; on an ARM machine the GPU-capable version took 9.7 GB of disk.

## Stop it

**Stop everything** ends every job and permission at once and blocks new ones until you turn Capri back on. It is on the page and in the tray menu. Closing the app does the same.

## Check afterwards

The log is on the page and in `audit.jsonl` in the app's data folder (`~/.config/capri-host`, `%AppData%\capri-host` or `~/Library/Application Support/capri-host`). `capri-host -verify-audit` checks that no line was changed.

To remove Capri, delete the file and that folder.
