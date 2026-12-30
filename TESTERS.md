# Testing Capri (early build)

Capri lets your computer borrow another computer to render Blender scenes. The other person approves every request.

## What you need
- Two Windows PCs that you own, or whose owner has agreed, on the same network or joined by a cable.
- Only test with people you trust. This is an early build and nobody outside the project has reviewed it.

## Set up
1. **Your PC:** run `CapriSetup.exe`. Windows may warn that the publisher is unknown, because the build is not signed.
   If Windows Firewall asks, allow Capri on private networks.
2. **The other PC:** in Capri, open **Computers** and press **Connect another computer**, open that address on the other PC, and run the downloaded file.
3. Connect the two when asked, on both screens.
4. On your PC, open **Jobs**, then **Set a job up by hand**, pick a `.blend` file, and try two or three frames.
5. On the other PC, read the request and click **Allow this**.

## Several computers at once
Connect more than one and Capri shares the work by how fast each one really is:
- **Animations:** each computer gets frames to match its speed. If one leaves, the others finish its frames.
- **One picture:** a long Cycles render is split between computers with the same Blender version, when that saves at least a fifth of the time.
- **The same program many times**, or once for each file in a folder: every computer keeps taking the next one.
- **Training:** one training run stays on the fastest computer. With several equally fast ones, each tries different settings and Capri keeps the best model. This doesn't make one run faster.

## Optional: render without a click each time
On the other PC, open Capri host, find your Capri under **Connect**, and press **Let it work without asking**. Its owner
sets the hours and limits. That PC has to stay awake. Pressing **Stop everything** switches the rules off.

## Optional: a computer on another Wi-Fi
1. On your PC, open **Computers**, press **Turn on** under "Computers on other Wi-Fi", and sign in to Tailscale (free for
   personal use).
2. Connect the other PC once on the same Wi-Fi. There, its owner presses **Allow from other Wi-Fi**.
3. On your PC, press **Approve**. From then on it connects from anywhere. Only you sign in, never the other owner.

Use a Tailscale account just for Capri, or limit it in Tailscale's access rules: by default, computers on one account can
reach each other.

## For plain-speech requests
On your PC, install [Ollama](https://ollama.com) and run `ollama pull qwen3.5:4b` (about 3.4 GB). Without it, Capri only
understands a few fixed phrases.

## Optional: training on an NVIDIA card
Works on Windows with a GTX 16, RTX 20 or newer card and NVIDIA driver 580 or newer. Docker isn't needed.

1. Open Capri host on that PC. If the driver is too old, the page says so.
2. On your PC, ask Capri to train on a folder of pictures, with one subfolder for each kind.
3. On the other PC, leave **Use the GPU** ticked, tick **Download the training kit** (about 2.3 GB, 3.5 GB unpacked, only once) and press **Allow this**.
4. Capri host first trains for a moment on the card. If that fails, it says why on its page and uses the processor.

Please send the card's name, how long training took, and any message about the card on the Capri host page.

## Please report
- Did it connect? Did the frames arrive?
- The other PC's graphics card, and whether the finished message says it was used.
- Whether Blender was already installed there.
- Any message that didn't make sense.

## Known limits
- Never yet tried between two physical computers.
- Downloading Blender onto the other PC has only been tried against a stand-in site.
- On Windows, Blender renders, training and Python programs run in the safety box. Training there can use an NVIDIA GTX 16, RTX 20 or newer card. AMD and Intel cards render, but training on those PCs uses the processor.
