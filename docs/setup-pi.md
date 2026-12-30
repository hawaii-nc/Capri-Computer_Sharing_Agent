# Set up the Raspberry Pi 5

**Status: written from Raspberry Pi's documentation, not yet followed on a real Pi.** If a step is wrong, fix it here.

## 1. Flash the card

Use Raspberry Pi Imager 2.x and **Raspberry Pi OS (64-bit), Trixie, dated 2025-10-20 or newer**. In the customisation screens set a user name, Wi-Fi and SSH. For the cable link, also turn on **USB Gadget Mode** under Interfaces & Features.

On a card that is already running Trixie:

```bash
sudo apt update && sudo apt install rpi-usb-gadget
sudo rpi-usb-gadget on
sudo reboot
```

## 2. Install Capri

```bash
sudo apt install -y git
git clone <your repo address> capri
sudo capri/capri-pi/deploy/install.sh
capri status        # "Nothing to do."
```

That creates `/opt/capri`, a service that starts at boot, and `~/.capri`, which holds the key, memory and saves. Back up `~/.capri` if you care about them, and treat the backup like a password.

## 3. Connect to a computer

Set up the [host app](setup-host.md) first.

| Way | What to do | Good to know |
|---|---|---|
| USB-C cable | Plug the Pi's USB-C port into the computer | The host app looks for the Pi at `10.12.194.1`. Linux and macOS use a built-in driver. Windows needs Raspberry Pi's RNDIS driver, once, with admin rights. |
| Same Wi-Fi | Nothing | The host app finds the Pi by itself. Many campus and guest networks block devices from seeing each other. |
| By hand | `capri address` prints addresses and QR codes | Type the address under Connect in the host app. |

### Power over the cable

In gadget mode the Pi's only power input is also its data port, so the computer has to power it. The Pi 5 is designed for 5 V at 5 A. Laptop USB-C ports usually stop at 3 A, and some at 1.5 A. A Pi doing only Capri's own work may run on that, but expect low-power warnings, keep other USB devices off it, and don't train on the Pi while it is powered this way. If it restarts, use a powered USB hub between the two, or power it normally and connect over Wi-Fi. A restart loses nothing: tasks go back in the queue and resume from the last save.

### If you want Windows without a driver

`capri-pi/deploy/usb-ncm-experimental.sh` makes the Pi an NCM device, which Windows 11 has its own driver for. It has never been run on hardware. Turn `rpi-usb-gadget` off before trying it.

## 4. Pair, once per computer

```bash
capri pair
```

Press **Pair with it** in the host app. Both show six digits. Say yes on both only if they are the same.

## 5. Use it

```bash
capri ask "Train a digit classifier for 60 epochs"
capri train --where host --epochs 40
capri run ./my-sim -- python3 in/main.py      # the folder arrives as in/, results go in out/
capri code "Make the failing tests pass"      # the owner picks the folder on the host
capri tasks
capri log <id>
```

Finished files are in `~/.capri/results/<id>/`.

### Capri's own page

`capri link` prints a private link. It only works on the Pi by default. From another computer, tunnel to it: `ssh -L 8080:127.0.0.1:8080 you@raspberrypi.local`, then open the link. `capri serve --web-bind 0.0.0.0` opens it to the whole network over plain HTTP, which lets others on that network read the login, so only do that at home.

### Which model does the thinking

| Command | Where it runs |
|---|---|
| `capri provider host` | Default. The host owner's Ollama, if they allow it. |
| `capri provider ollama --model NAME --url URL` | An Ollama server of yours, on the Pi or on your network |
| `capri provider openai --url URL --model NAME` | Any service with an OpenAI-style API. Put `CAPRI_API_KEY=...` in `~/.capri/secrets.env` and restart the service. |
| `capri provider none` | Fixed rules only. Training and running code still work. |
