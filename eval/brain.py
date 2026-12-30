"""How well does a small model understand what people ask Capri?   python eval/brain.py [practice|test|extra] model [model ...]"""
import asyncio, sys, time
from pathlib import Path
sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "capri-pi"))
from capri import brain
from capri.providers import OllamaModel, ProviderError

# (what someone might say, the right job, the numbers they gave)
PRACTICE = [
    ("teach it to tell my cats apart, pics are in C:\\cats", "train_pictures", {}),
    ("i got sales data in excel can it guess next months numbers", "train_table", {}),
    ("render my animation frames 1 to 250", "render_blender", {"first_frame": 1, "last_frame": 250}),
    ("make captions for this lecture recording", "subtitles", {}),
    ("these videos are huge shrink them", "convert_media", {}),
    ("run train.py on the other pc", "run_program", {}),
    ("my tests are failing can you fix them", "edit_code", {}),
    ("hey whats up", "just_talk", {}),
    ("fold this protein sequence for my bio class", "something_new", {}),
    ("make a chatbot that talks like me from my discord messages", "tune_text_model", {}),
    ("train on my leaf photos for 40 epochs", "train_pictures", {"rounds": 40}),
    ("what can you do", "just_talk", {}),
]
TEST = [
    ("ok so i have like 2000 photos of rocks sorted in folders and i want it to learn which rock is which", "train_pictures", {}),
    ("I want too train my model on images", "train_pictures", {}),
    ("make something that knows if a plant is sick from a picture, do 25 rounds", "train_pictures", {"rounds": 25}),
    ("use my x-ray images to build a classifier, 100 epochs please", "train_pictures", {"rounds": 100}),
    ("predict house prices from houses.csv", "train_table", {}),
    ("theres a spreadsheet of my workouts, figure out what makes me run faster", "train_table", {}),
    ("which customers are gonna quit, i have a table of them", "train_table", {}),
    ("fine tune a small llm on my essays so it writes like me", "tune_text_model", {}),
    ("i exported all my whatsapp chats, make an ai version of me", "tune_text_model", {}),
    ("train a language model on my poems for 3 epochs", "tune_text_model", {"rounds": 3}),
    ("render C:\\art\\city.blend", "render_blender", {}),
    ("can you do frames 40 through 90 of my blender scene on my friends computer", "render_blender", {"first_frame": 40, "last_frame": 90}),
    ("my laptop dies every time i render, do it on the gaming pc", "render_blender", {}),
    ("just render frame 12 so i can check the lighting", "render_blender", {"first_frame": 12}),
    ("i need the whole 3d animation done by tonight its 600 frames starting at 1", "render_blender", {"first_frame": 1, "last_frame": 600}),
    ("write down everything they say in this podcast", "subtitles", {}),
    ("my grandma cant hear well, put text on these family videos", "subtitles", {}),
    ("transcribe interview.mp3", "subtitles", {}),
    ("turn all these mov files into mp4", "convert_media", {}),
    ("make my 4k clips 1080p", "convert_media", {}),
    ("i need these wavs as mp3s", "convert_media", {}),
    ("i have a python file simulate.py, run it on the fast one", "run_program", {}),
    ("execute my script with the gpu over there", "run_program", {}),
    ("theres a bug in my game where the player falls through the floor, sort it out", "edit_code", {}),
    ("add a dark mode to my website project", "edit_code", {}),
    ("write unit tests for my repo", "edit_code", {}),
    ("find the best route between 500 cities", "something_new", {}),
    ("make 200 pictures of dragons with ai", "something_new", {}),
    ("is my friends pc connected?", "just_talk", {}),
    ("thanks that worked great", "just_talk", {}),
]

# written after the first test, to separate two models that scored nearly the same
EXTRA = [
    ("theres a spreadsheet of my workouts, figure out what makes me run faster", "train_table", {}),  # timed out for 4b the first time
    ("sort my bird photos by species automatically", "train_pictures", {}),
    ("learn what my handwriting looks like from these scans, 60 rounds", "train_pictures", {"rounds": 60}),
    ("guess tomorrows temperature from this weather csv", "train_table", {}),
    ("which students might fail? grades are in a table", "train_table", {}),
    ("teach a chatbot to answer like our company manual", "tune_text_model", {}),
    ("make an ai that writes lyrics like mine, i have all my songs in a text file", "tune_text_model", {}),
    ("do frames 200 to 300 of the spaceship scene", "render_blender", {"first_frame": 200, "last_frame": 300}),
    ("my blend file takes forever can someone elses gpu do it", "render_blender", {}),
    ("i want captions on my youtube video", "subtitles", {}),
    ("type out what was said in the meeting recording", "subtitles", {}),
    ("this video is 8 gigs i need it under 1", "convert_media", {}),
    ("resize all these photos to 1000 pixels wide", "convert_media", {}),
    ("start my simulation script on the other computer", "run_program", {}),
    ("main.py needs more ram than i have, run it over there", "run_program", {}),
    ("make the login page of my app look nicer", "edit_code", {}),
    ("why does my program crash when i click save? fix it", "edit_code", {}),
    ("crack this sudoku with a million cells", "something_new", {}),
    ("how long will my render take", "just_talk", {}),
    ("good morning capri", "just_talk", {}),
]


async def score(model, cases):
    p = OllamaModel("http://127.0.0.1:11434", model)
    t = time.time()
    await brain.understand("hello", p)
    first, right, nums, times = time.time() - t, 0, 0, []
    for text, job, want in cases:
        t = time.time()
        try:
            r = await brain.understand(text, p)
        except ProviderError as e:
            r = {"job": f"ERROR {e}"}
        times.append(time.time() - t)
        ok, ok_n = r["job"] == job, all(r.get(n) == want.get(n) for n in brain.NUMBERS)
        right += ok; nums += ok_n
        if not (ok and ok_n):
            print(f"   {text[:70]!r}: wanted {job} {want or ''}, got {r['job']} { {k: v for k, v in r.items() if k != 'job' and v is not None} or ''}")
    times.sort()
    print(f"{model}: job {right}/{len(cases)}, numbers {nums}/{len(cases)}, first answer {first:.0f} s, then typically {times[len(times) // 2]:.1f} s, slowest {times[-1]:.1f} s", flush=True)


if __name__ == "__main__":
    for m in sys.argv[2:]:
        asyncio.run(score(m, {"practice": PRACTICE, "extra": EXTRA}.get(sys.argv[1], TEST)))
