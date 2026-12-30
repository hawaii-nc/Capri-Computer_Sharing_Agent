# Evaluation

## Run it

```bash
make test                      # protocol, sandbox rules, mock host and mock Capri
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

Results so far are in [`eval/results/bench.md`](../eval/results/bench.md). They come from one Linux VM talking to itself, so they show the software's overhead and say nothing about a cable, or how fast a person clicks.
