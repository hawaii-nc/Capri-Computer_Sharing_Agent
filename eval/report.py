#!/usr/bin/env python3
"""Run on the Pi: turns Capri's own history into a table, e.g. the same training on the Pi and on a host.

  capri train --where pi   --epochs 40 --copies 10
  capri train --where host --epochs 40 --copies 10
  python3 eval/report.py > runs.csv
"""
import csv, json, os, sqlite3, sys
from pathlib import Path
db = sqlite3.connect(f"file:{Path(os.environ.get('CAPRI_HOME', '~/.capri')).expanduser()}/capri.db?mode=ro", uri=True)
w = csv.writer(sys.stdout)
w.writerow("task kind place status seconds resumed_from_save lost_s epochs copies width accuracy train_seconds backend device".split())
for tid, place, start, end, status, res, lost, kind, params, result in db.execute("SELECT a.task,a.place,a.started,a.ended,a.status,a.resumed_from,a.lost_s,t.kind,t.params,t.result FROM attempts a JOIN tasks t ON t.id=a.task ORDER BY a.id"):
    p, m = json.loads(params), json.loads(result or "{}").get("metrics", {})
    w.writerow([tid, kind, place, status, round((end or start) - start, 2), res, lost and round(lost, 2), p.get("epochs"), p.get("copies"), p.get("width"), m.get("accuracy"), m.get("train_seconds"), m.get("backend"), m.get("device")])
