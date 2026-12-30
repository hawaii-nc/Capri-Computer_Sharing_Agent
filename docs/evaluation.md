# Evaluation

## Run it

```bash
make test                      # protocol, sandbox rules, mock host and mock Pi
docker build -t capri/ml:1 - < capri-host/assets/ml.Dockerfile
make e2e                       # real processes, real containers
make bench                     # writes eval/results/bench.json and bench.md
```

## What is measured

| Question | How | Where |
|---|---|---|
| Can a job read personal files or secrets? | Marked fake files, credentials and variables on the host; the job searches every file it can see. | `test_canary_*` |
| Can it reach the network? | Tries the internet, the host and DNS. A control first shows that an ordinary container **can** reach the same listener. | `test_canary_*`, `test_network_allowlist_*` |
| Does stopping work? | Expiry, denial, cancel, pause and stop button, all mid-job. | `test_expired_*`, `test_kill_switch_*` |
| What does an unplug cost? | The host is killed at a random moment; epochs that had to be repeated are counted. | `bench.py`, `test_unplug_and_resume` |
| Does resuming change the answer? | A resumed NumPy run has to give exactly the same weights as an unbroken one. | `test_training_resume_matches_an_unbroken_run` |
| What does Capri cost? | The same training in the same image, with and without Capri. | `bench.py` |

Results so far are in [`eval/results/bench.md`](../eval/results/bench.md). They come from one Linux VM talking to itself, so they show the software's overhead and say nothing about a Pi, a cable, or how fast a person clicks.

## Still to do for the paper

These need your hardware.

1. **Pi against a borrowed host.** On the Pi, install PyTorch if you want both sides to use it, then:
   ```bash
   for i in 1 2 3 4 5; do
     capri train --where pi   --epochs 40 --copies 10
     capri train --where host --epochs 40 --copies 10
   done
   python3 eval/report.py > runs.csv
   ```
   Check the `backend` column. Comparing NumPy on the Pi with PyTorch on the host compares two different models, not two computers. Add `--backend numpy` to both commands to use the same one everywhere.
2. **Plug-in to first useful work**, timed by hand from the cable going in, with someone who hasn't seen the app. The acceptance target is under a minute.
3. **Lost work with a real cable**, at least 10 pulls at random times, for save intervals of 2, 5 and 30 seconds. An unplug can take up to 15 s to be noticed.
4. **All of the above per OS and link type** (USB, Wi-Fi).
5. **A small user study** of the consent screen: can people say afterwards what they allowed? That involves people, so ask your IRB before starting.

Timing measurements on the Pi are off by default. `capri metrics on` stores them in Capri's own database. Nothing is ever uploaded.

## Reporting

Give the machine, OS, container engine, image digest and number of runs. Report medians with ranges. Run each condition at least 5 times and alternate them, so a warm cache or a hot CPU doesn't favour one side.
