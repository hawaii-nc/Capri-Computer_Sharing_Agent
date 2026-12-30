import pytest

from capri import brain
from capri.providers import ProviderError


def form(job, **n):
    return {"job": job, "first_frame": None, "last_frame": None, "rounds": None, **n}


def test_numbers_the_user_never_said_are_dropped():
    r = brain.checked(form("render_blender", first_frame=1, last_frame=250), "render up to frame 250")
    assert (r["first_frame"], r["last_frame"]) == (None, 250)
    assert brain.checked(form("subtitles", rounds=3), "caption 3 videos")["rounds"] is None


def test_an_invented_job_is_refused():
    with pytest.raises(ProviderError):
        brain.checked(form("delete_everything"), "hi")


def test_plan_asks_only_for_what_is_missing(tmp_path):
    f = tmp_path / "my scene.blend"
    f.write_bytes(b"x")
    text = f'render "{f}" frame 4'
    p = brain.plan(form("render_blender", first_frame=4), text)
    assert p["path"] == str(f) and p["need"] is None and (p["first"], p["last"]) == (4, 4)
    p = brain.plan(form("render_blender"), "render my scene")
    assert p["need"] == "blend" and p["ask"] and not p["frames_said"]


def test_a_job_without_a_recipe_says_so():
    p = brain.plan(form("subtitles"), "caption this")
    assert not p["ready"] and "yet" in p["say"]


def test_the_person_can_correct_it():
    p = brain.corrected("render_blender", "do 5 to 20 of my scene")
    assert p["job"] == "render_blender" and (p["first"], p["last"]) == (5, 20) and p["need"] == "blend"
    with pytest.raises(ValueError):
        brain.corrected("just_talk", "x")
