"""Plays whole jobs with a fake clock, on computers as different as people really have."""
import heapq

import pytest

from capri.sharing import Split, cards, guess, hardware, pour, trains_on_card

RTX = {"name": "NVIDIA GeForce RTX 4070", "memory_mb": 12282}
BOX = [{"name": "docker", "tier": "container", "ready": True}]


def play(n, hosts, guesses=None, until=1e6):
    """hosts: name -> dict(pace, start, joins, leaves, slow=(from, times)). Returns seconds taken and who did how many."""
    now, q, seq = [0.0], [], [0]
    s = Split(range(1, n + 1), clock=lambda: now[0])
    alive = set()

    def at(t, *e):
        seq[0] += 1
        heapq.heappush(q, (t, seq[0], *e))

    def ask(name):
        h = hosts[name]
        mine = s.take(name)
        if mine:
            step(name, mine, 0, now[0] + h.get("start", 30))
        else:
            at(now[0] + 1, "ask", name)

    def step(name, mine, i, t):
        h = hosts[name]
        d = h["pace"] * (h["slow"][1] if "slow" in h and t >= h["slow"][0] else 1)
        at(t + d, "done", name, mine, i, d)

    for k, h in hosts.items():
        at(h.get("joins", 0), "join", k)
        if "leaves" in h:
            at(h["leaves"], "leave", k)
    while q and not s.finished():
        now[0], _, what, name, *x = heapq.heappop(q)
        assert now[0] < until, "never finishes"
        if what == "join":
            alive.add(name)
            s.join(name, (guesses or {}).get(name, 60 / hosts[name]["pace"]), hosts[name].get("start", 30))
            ask(name)
        elif what == "leave":
            alive.discard(name)
            s.give_back(name)
        elif name in alive and what == "ask":
            ask(name)
        elif name in alive:
            mine, i, d = x
            s.measured(name, d)
            s.finish(mine[i], name)
            if s.lists.get(name) and i + 1 < len(mine) and mine[i + 1] in s.lists[name]:
                step(name, mine, i + 1, now[0])
            else:
                ask(name)
    assert s.finished() and len(s.done) == n
    return now[0], {k: s.count(k) for k in hosts}


THREE = dict(rtx=dict(pace=6), amd=dict(pace=15), cpu=dict(pace=60))
ROUGH = dict(rtx=8, amd=5, cpu=1)


@pytest.mark.parametrize("name,n,hosts,ideal,slack", [
    ("long animation", 300, THREE, 1230, 1.06),
    ("short animation", 20, THREE, 114, 1.35),
    ("three frames", 3, THREE, 45, 1.4),
    ("slow one first", 300, dict(cpu=dict(pace=60), amd=dict(pace=15, joins=1), rtx=dict(pace=6, joins=2)), 1230, 1.06),
    ("RTX joins late", 150, dict(amd=dict(pace=15), cpu=dict(pace=60), rtx=dict(pace=6, joins=300)), 834, 1.15),
    ("RTX leaves", 150, dict(rtx=dict(pace=6, leaves=300), amd=dict(pace=15), cpu=dict(pace=60)), 1290, 1.15),
    ("RTX slows down", 150, dict(rtx=dict(pace=6, slow=(200, 8)), amd=dict(pace=15), cpu=dict(pace=60)), 1230, 1.15),
    ("slow uploads", 100, dict(rtx=dict(pace=6, start=50), amd=dict(pace=15, start=230), cpu=dict(pace=60, start=230)), 515, 1.15),
])
def test_close_to_the_best_possible(name, n, hosts, ideal, slack):
    for guesses in (None, ROUGH):
        took, who = play(n, hosts, guesses)
        print(f"{name:18}{'right guess' if guesses is None else 'rough guess':12} {took:6.0f} s, best possible {ideal}, {took / ideal:.2f}x  {who}")
        assert took <= ideal * slack


def test_a_very_weak_computer_never_makes_it_slower():
    hosts = dict(strong=dict(pace=10, start=10), weak=dict(pace=1200, start=10))
    alone, _ = play(40, dict(strong=hosts["strong"]))
    for order in (hosts, dict(reversed(hosts.items()))):
        assert play(40, order)[0] <= alone * 1.05
        assert play(40, order, dict(strong=10, weak=5))[0] <= alone * 1.15  # even when the guess about it is badly wrong


def test_a_stuck_last_frame_is_done_again_elsewhere():
    now = [0.0]
    s = Split([1], clock=lambda: now[0])
    s.join("a", 5), s.join("b", 5)
    assert s.take("a") == [1] and s.take("b") == []
    now[0] = 600
    assert s.take("b") == [1]
    assert s.finish(1, "b") and not s.finish(1, "a") and s.finished() and s.lists == {"a": [], "b": []}


def test_a_copied_item_is_not_handed_out_a_third_time():
    now = [0.0]
    s = Split([1], clock=lambda: now[0])
    for w in "abc":
        s.join(w, 5)
    s.take("a")
    now[0] = 600
    assert s.take("b") == [1] and s.take("c") == []
    s.give_back("b")
    assert s.waiting == []  # a still has it
    s.give_back("a")
    assert s.waiting == [1]


def test_speeds_are_learned_by_comparison():
    s = Split(range(4))
    s.join("a", 10), s.join("b", 1)
    s.measured("a", 10)
    assert s.learned() == {}
    s.measured("b", 20)  # only half as fast, not a tenth
    v = s.learned()
    assert round(v["a"] / v["b"], 3) == 2


def test_what_counts_as_a_card():
    chip = {"gpus": [{"name": "Intel(R) Graphics"}, {"name": "AMD Radeon(TM) Graphics"}, {"name": "AMD Radeon 780M Graphics"}], "cpus": 24}
    amd = {"gpus": [{"name": "AMD Radeon RX 7800 XT"}], "cpus": 24, "runtimes": BOX}
    rtx = {"gpus": [{"name": "Intel(R) UHD Graphics 770"}, RTX], "cpus": 8, "runtimes": BOX}
    assert not cards(chip) and hardware(chip) == "Built-in graphics" and hardware(amd) == "AMD graphics" and hardware(rtx) == "NVIDIA graphics"
    assert guess(rtx, "render") > guess(amd, "render") > guess(chip, "render")
    assert guess(rtx, "train") > guess(amd, "train") and not trains_on_card(amd)  # training cannot use the AMD card
    assert not trains_on_card({**rtx, "runtimes": []})


def test_pour_leaves_out_a_computer_that_would_hold_things_up():
    got = pour(128, {"rtx": 10, "amd": 10, "cpu": 400}, {"rtx": 1, "amd": 2.5, "cpu": 10})
    assert sum(got.values()) == 128 and "cpu" not in got and got["rtx"] > 2 * got["amd"]


def test_a_card_trains_in_the_safety_box_only_when_the_host_says_so():
    plain = {"gpus": [{"name": "NVIDIA GeForce RTX 4070"}], "cpus": 12, "runtimes": [{"tier": "sandbox", "ready": True}]}
    ready = {**plain, "gpus": [{"name": "NVIDIA GeForce RTX 4070", "train": True}]}
    assert not trains_on_card(plain) and trains_on_card(ready)
    assert guess(ready, "train") > 5 * guess(plain, "train")
