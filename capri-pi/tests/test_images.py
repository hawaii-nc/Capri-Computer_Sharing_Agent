import json

import pytest
from PIL import Image

from capri import images


def test_pictures_are_packed_and_sentences_understood(tmp_path):
    for kind in ("cats", "dogs"):
        (tmp_path / "my pets" / kind).mkdir(parents=True)
        for i in range(5):
            Image.new("RGB", (90, 60), (i * 40, 0, 0)).save(tmp_path / "my pets" / kind / f"{i}.png")
    (tmp_path / "my pets" / "cats" / "bad.jpg").write_bytes(b"no")
    files, info = images.prepare(str(tmp_path / "my pets"))
    assert info == {"classes": ["cats", "dogs"], "count": 10, "skipped": 1}
    assert json.loads(files["meta.json"])["labels"] == [0] * 5 + [1] * 5
    sentence = f"Train my model on the photos in {tmp_path / 'my pets'} for 5 rounds."
    assert images.wants(sentence) and images.find_folder(sentence) == str(tmp_path / "my pets")
    assert not images.wants("train a digit classifier")
    with pytest.raises(ValueError):
        images.prepare(str(tmp_path / "my pets" / "cats"))
