# Demo script, about 5 minutes

**Before:** both apps running and already paired. Images `python:3.12-slim` and `capri/ml:1` already on the host. A project folder with one failing test. Try it once the same day.

1. **Plug in.** Connect the cable. The page shows it as connected. "It's connected, and it can't do anything yet."
2. **Ask.** On the Pi: `capri train --where host --epochs 200 --copies 10`. The consent page appears. Point out: internet off, no folder, an end time.
3. **Allow it.** Training starts and the ring fills with real progress.
4. **Pull the cable** at around 40%. Capri waits on the Pi with its last save.
5. **Plug into a second computer**, or the same one. Allow it again. It carries on from the save, not from zero.
6. **Show the result.** `capri tasks`, then `~/.capri/results/<id>/metrics.json`. `resumed_from` proves the resume.
7. **Coding.** `capri code "Make the failing test pass"`. Pick the folder. Show the diff, then `git status` to prove the folder is untouched. Then accept it.
8. **Stop button.** Start any job and press Stop everything.
9. **The log.** Scroll through "What happened". It names every file count, download and blocked connection.

**If something breaks:** use the typed address if the cable isn't seen, and have a screen recording ready for the coding step, since that depends on the language model.
