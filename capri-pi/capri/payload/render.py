"""Runs inside Blender on the borrowed computer: renders each frame and hands it back as soon as it is saved.

Frames Capri already has are listed in in/done.json and skipped, so a render carries on after a disconnect.
One picture can be shared: CAPRI_JOB_STILL says which part of that this run does (see `still` below).
"""
import json
import os
import re
import sys
import time

import bpy

# The host only takes numbers as metrics, and treats a message with anything else in them as plain text.
say = lambda **k: print("CAPRI " + json.dumps(k), flush=True)
job = json.load(open("in/render.json", encoding="utf-8"))
done = set(json.load(open("in/done.json", encoding="utf-8")))
scene = bpy.context.scene
out = os.path.abspath("out")
os.makedirs(out, exist_ok=True)

# EEVEE needs a screen, which a container does not have
if scene.render.engine != "CYCLES" and sys.platform.startswith("linux") and not os.environ.get("DISPLAY"):
    print(f"{scene.render.engine} cannot run without a screen, so this renders with Cycles instead")
    scene.render.engine = "CYCLES"

# Graphics cards to try, best first. A card that fails or runs out of memory is dropped and the next one takes over.
BUILT_IN = re.compile(r"intel\(r\) (u?hd |iris|graphics)|radeon\(tm\) graphics|radeon graphics|vega \d+ graphics|radeon(\(tm\))? \d{3}m\b", re.I)
ways, device = [], "the processor"


def find_cards():
    prefs = bpy.context.preferences.addons["cycles"].preferences
    for kind in ("OPTIX", "CUDA", "HIP", "METAL", "ONEAPI"):
        try:
            prefs.compute_device_type = kind
            prefs.get_devices()
        except (TypeError, ValueError, RuntimeError):
            continue
        names = [d.name for d in prefs.devices if d.type == kind]
        own = [n for n in names if not BUILT_IN.search(n)]
        if names:
            ways.append((0 if own else 1, kind, own or names))  # a real card before a built-in one, and never both together
    ways.sort(key=lambda w: w[0])


def next_device():
    global device
    if ways:
        _, kind, names = ways.pop(0)
        prefs = bpy.context.preferences.addons["cycles"].preferences
        prefs.compute_device_type = kind
        prefs.get_devices()
        for d in prefs.devices:
            d.use = d.type == kind and d.name in names
        scene.cycles.device, device = "GPU", f"{names[0]} ({kind})"
    else:
        scene.cycles.device, device = "CPU", "the processor"


cycles = scene.render.engine == "CYCLES"
if cycles:
    if os.environ.get("CAPRI_JOB_GPU") == "1":
        find_cards()
    next_device()


def render(name):
    """Render to out/<name>, moving on to the next device if this one gives up. Returns the file and the seconds it took."""
    while True:
        t = time.time()
        scene.render.filepath = os.path.join(out, name)
        try:
            bpy.ops.render.render(write_still=True)
            saved = [x for x in os.listdir(out) if x.startswith(name + ".")]
            if saved:
                return saved[0], time.time() - t
            why = "nothing was saved"
        except RuntimeError as e:
            why = str(e).strip()
        if not cycles or scene.cycles.device == "CPU":
            sys.exit(f"{name} could not be rendered: {why}")
        print(f"{device} could not render this ({why[:300]}), so the next device takes over")
        next_device()


image = scene.render.image_settings
if image.file_format.startswith(("FFMPEG", "AVI")):  # frames are sent one at a time, so no video container
    if hasattr(image, "media_type"):
        image.media_type = "IMAGE"
    image.file_format = "PNG"
scene.render.use_file_extension = True



# ---- one picture on several computers ----
def can_split():
    c, r = scene.cycles, scene.render
    group = getattr(scene, "compositing_node_group", None)
    return (cycles and not (r.use_compositing and group) and not (r.use_sequencer and scene.sequence_editor and len(scene.sequence_editor.strips)) and not r.use_multiview and not r.use_border
            and sum(v.use for v in scene.view_layers) == 1 and not c.time_limit and image.file_format != "OPEN_EXR_MULTILAYER" and hasattr(c, "use_sample_subset"))


def as_part():
    """Keep everything the parts need to be added up exactly, and denoised afterwards."""
    layer = next(v for v in scene.view_layers if v.use)
    layer.cycles.denoising_store_passes = scene.cycles.use_denoising
    layer.cycles.pass_debug_sample_count = True
    scene.cycles.use_denoising = False
    image.media_type = "MULTI_LAYER_IMAGE"
    image.file_format, image.color_depth, image.use_exr_interleave = "OPEN_EXR_MULTILAYER", "32", True


def time_samples():
    """Seconds to load the scene, and for each sample, from two short renders."""
    c, keep, fmt = scene.cycles, {}, (getattr(image, "media_type", "IMAGE"), image.file_format, image.color_depth)
    for k in ("use_sample_subset", "sample_offset", "sample_subset_length", "use_denoising", "use_adaptive_sampling"):
        keep[k] = getattr(c, k)
    image.media_type, image.file_format = "IMAGE", "PNG"
    c.use_denoising, c.use_adaptive_sampling, c.use_sample_subset, c.sample_offset = False, False, True, 0
    persist, scene.render.use_persistent_data = scene.render.use_persistent_data, True
    c.sample_subset_length = 1
    _, first = render("timing")
    _, one = render("timing")  # the first also compiles and loads; that is not what a sample costs
    n = 1
    while True:
        n = min(c.samples, max(2, n * 4))
        c.sample_subset_length = n
        _, many = render("timing")
        if many > 4 or n >= c.samples:
            break
    os.remove(os.path.join(out, "timing.png"))
    for k, v in keep.items():
        setattr(c, k, v)
    image.media_type, image.file_format = fmt[:2]
    image.color_depth, scene.render.use_persistent_data = fmt[2], persist
    return 4 + first, max(1e-4, (many - one) / max(1, n - 1))  # Blender itself takes a few seconds to start


def join_parts():
    """Add the parts up, weighted by their samples, then denoise and save the way the scene asks for."""
    import OpenImageIO as oiio
    keep = (getattr(image, "media_type", "IMAGE"), image.file_format, image.color_depth)
    parts = []
    for name, samples in json.load(open("in/parts.json", encoding="utf-8")):
        src, dst = os.path.join("in", name), os.path.abspath(os.path.join("in", "w-" + name))
        i, specs, data, n = oiio.ImageInput.open(src), [], [], 0
        if not i:
            sys.exit(f"{name} could not be read")
        while i.seek_subimage(n, 0):
            spec = oiio.ImageSpec(i.spec())
            for x in list(spec.extra_attribs):  # Blender writes the total here, and would weigh every part the same
                if x.name.startswith("cycles.") and x.name.endswith(".samples"):
                    spec.attribute(x.name, str(samples))
            specs.append(spec)
            data.append(i.read_image(n, 0, 0, spec.nchannels, oiio.FLOAT))
            n += 1
        i.close()
        o = oiio.ImageOutput.create(dst)
        if not o.open(dst, tuple(specs)):
            sys.exit(o.geterror())
        for k, a in enumerate(data):
            if k and not o.open(dst, specs[k], "AppendSubimage") or not o.write_image(a):
                sys.exit(o.geterror())
        o.close()
        parts.append(dst)
    whole = parts[0]
    for k, p in enumerate(parts[1:]):
        to = os.path.abspath(f"in/sum{k}.exr")
        bpy.ops.cycles.merge_images(input_filepath1=whole, input_filepath2=p, output_filepath=to)
        whole = to
    group = bpy.data.node_groups.new("Capri", "CompositorNodeTree")
    group.interface.new_socket("Image", in_out="OUTPUT", socket_type="NodeSocketColor")
    pic, end = group.nodes.new("CompositorNodeImage"), group.nodes.new("NodeGroupOutput")
    pic.image = bpy.data.images.load(whole)
    socket = {x.name: x for x in pic.outputs}
    colour = socket.get("Combined") or pic.outputs[0]
    if scene.cycles.use_denoising and "Denoising Albedo" in socket and "Denoising Normal" in socket:
        d = group.nodes.new("CompositorNodeDenoise")
        for a, b in ((colour, "Image"), (socket["Denoising Albedo"], "Albedo"), (socket["Denoising Normal"], "Normal")):
            group.links.new(a, d.inputs[b])
        colour = d.outputs[0]
    group.links.new(colour, end.inputs[0])
    scene.compositing_node_group, scene.render.use_compositing = group, True
    image.media_type, image.file_format = keep[:2]
    image.color_depth = keep[2]


mode = os.environ.get("CAPRI_JOB_STILL", "")
if mode:
    scene.frame_set(job["start"])
    final = f"frame_{job['start']:05d}"
    if mode in ("try", "look"):
        ok, samples = can_split(), scene.cycles.samples if cycles else 0
        load, each = time_samples() if ok else (0, 0)
        size = scene.render.resolution_percentage / 100
        info = dict(still_ok=int(ok), still_samples=samples, still_sample_s=each, still_load_s=round(load, 1), still_version=bpy.app.version[0] * 10000 + bpy.app.version[1] * 100 + bpy.app.version[2],
                    still_pixels=scene.render.resolution_x * scene.render.resolution_y * size * size)
        print(f"{device}: {each:.3f} seconds a sample, {samples} samples" if ok else "This scene has to be rendered in one piece")
        if mode == "try" and (not ok or each * samples < 90):  # quicker to just do it
            file, took = render(final)
            say(file=f"out/{file}", progress=1, message="picture finished", metrics=dict(frame_s=took))
        else:
            say(message=f"timed a few samples on {device}", metrics=info)
    elif mode == "part":
        first, count = int(os.environ["CAPRI_JOB_OFFSET"]), int(os.environ["CAPRI_JOB_COUNT"])
        as_part()
        scene.cycles.use_sample_subset, scene.cycles.sample_offset, scene.cycles.sample_subset_length = True, first, count
        say(message=f"rendering {count} of {scene.cycles.samples} samples on {device}")
        file, took = render("part")
        say(file=f"out/{file}", progress=1)
    elif mode == "join":
        join_parts()
        file, _ = render(final)
        say(file=f"out/{file}", progress=1, message="picture finished")
    print(f"Finished on {device}")
    sys.stdout.flush()
    raise SystemExit(0)

frames = list(range(job["start"], job["end"] + 1))
todo = [f for f in frames if f"frame_{f:05d}" not in done]
print(f"Rendering {len(todo)} of {len(frames)} frames with {scene.render.engine}{f' on {device}' if cycles else ''}")
start = time.time()
for n, f in enumerate(todo, 1):
    scene.frame_set(f)
    file, took = render(f"frame_{f:05d}")
    left = (time.time() - start) / n * (len(todo) - n)
    say(file=f"out/{file}", progress=(len(frames) - len(todo) + n) / len(frames),
        message=f"frame {f} of {job['end']}, about {int(left // 60)} min {int(left % 60)} s left",
        metrics=dict(frame_s=round(took, 3)))
print(f"Finished {len(todo)} frames in {time.time() - start:.0f} seconds{f' on {device}' if cycles else ''}")
