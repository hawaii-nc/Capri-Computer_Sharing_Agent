package main

// The training kit: Python, PyTorch and NumPy in Capri's own folder, so pictures can be trained on and Python
// programs run in the safety box without Docker. Every file is pinned to one exact version by its SHA-256.

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const kitVersion = "3.13.16-torch-2.16.0-2"

var kitTitle = map[string]string{"blender": "Blender " + blenderVersion, "python": "the training kit (Python, PyTorch and NumPy)"}

type kitFile struct {
	URL, SHA string
	Size     int64
}

// The first is Python itself; the rest are packages. msvc_runtime holds Microsoft's C++ files, which PyTorch needs
// and a freshly installed Windows doesn't have.
var kitBase = []kitFile{
	{"https://www.python.org/ftp/python/3.13.16/python-3.13.16-embed-amd64.zip", "97dae5274cc54867065e8d5a3226e48c35017ed332a0fdb0e27d5b5821961297", 11439094},
	{"https://files.pythonhosted.org/packages/c2/6e/7ba5696e9d8c1bcb01352f06e441497c308e84f75aba598400646ab31ca7/msvc_runtime-14.51.36231-cp313-cp313-win_amd64.whl", "f3c3ac4f733a774f6ae209567e533bfde6f72dc1c10977733bfe09ce01e5b624", 2052033},
	{"https://files.pythonhosted.org/packages/dd/8e/9fadd0a3e0d1b55537c201c2e7381366b1588a4e48f54dd99ae50d856232/numpy-2.6.0-cp313-cp313-win_amd64.whl", "7fb5108428ca11eee17d8323ffaa75a9e3b27dcf5a24d59195eaecbbc7a7a6a3", 14041948},
	{"https://files.pythonhosted.org/packages/49/d3/b8441a820a491ddfc024b0b0cf0393375b75ea13866d9c66727e54c2fc80/typing_extensions-4.16.0-py3-none-any.whl", "481caa481374e813c1b176ada14e97f1f67a4539ce9cfeb3f350d78d6370c2e8", 45571},
	{"https://files.pythonhosted.org/packages/a2/09/77d55d46fd61b4a135c444fc97158ef34a095e5681d0a6c10b75bf356191/sympy-1.14.0-py3-none-any.whl", "e091cc3e99d2141a0ba2847328f5479b05d94a6635cb96148ccb3f34671bd8f5", 6299353},
	{"https://files.pythonhosted.org/packages/13/f2/abeec3db71d221ccd3cd89d206be1fabf5a3ee7178862f5fba23a59607e0/mpmath-1.4.1-py3-none-any.whl", "dc4f0ea2304480d4a9a48a94c1020571558ade522b44a6912efac63a586e140f", 567787},
	{"https://files.pythonhosted.org/packages/7e/cd/fe58041e9011f307c490e3e17dd48cc516448f7c698a3f2d9d9d65d7e6a8/networkx-3.7-py3-none-any.whl", "e3fd2c13a7814cee3746340d8d7f8598a67f16a58bf47fb7f8793fab6efca1b0", 2142205},
	{"https://files.pythonhosted.org/packages/62/a1/3d680cbfd5f4b8f15abc1d571870c5fc3e594bb582bc3b64ea099db13e56/jinja2-3.1.6-py3-none-any.whl", "85ece4451f492d0c13c5dd7c13a64681a86afae63a5f347908daf103ce6d2f67", 134899},
	{"https://files.pythonhosted.org/packages/6f/36/163da64de88a13db79214ef75fa041be7fa13bdb42261cf5b7484de14bfb/markupsafe-3.0.4-cp313-cp313-win_amd64.whl", "1f1f9477e174582b0a1b583d60b66e1f2cf5d3fe12cee985e4aedf44766600e5", 14313},
	{"https://files.pythonhosted.org/packages/98/67/9a25620cfe8714d1cbc824dfa137726f51c3f96907d03481d59dc4b9a826/filelock-4.7.0-py3-none-any.whl", "4683ff145006a0a568ae9ebcacedab5b7c36974ff1852beb8d24eb543b68769b", 250968},
	{"https://files.pythonhosted.org/packages/6c/c0/a98505f18594f1bce828bb159cec0fcf9860562f1a2c85913409fc8f3d9e/fsspec-2026.9.0-py3-none-any.whl", "8dd6e646e99ea382bd85f97a45e6b526a442d79423a7dc673f1e2756d05fcb5f", 221738},
	{"https://files.pythonhosted.org/packages/ef/55/6dc6d6bb953bdfc52519a0059592c52b6e3b8ad51cf8256dffceb55b0610/setuptools-84.2.1-py3-none-any.whl", "ca140b45d5325a9478f880e351484f62fef15f336462e449ca0c03c873d589c2", 876263},
}
var kitCPU = []kitFile{
	{"https://download-r2.pytorch.org/whl/cpu/torch-2.16.0%2Bcpu-cp313-cp313-win_amd64.whl", "ab73394017443d418755507c4a14558c4e3f8814ca15595448c4a75249cf9a30", 132039034},
}

// PyTorch for NVIDIA cards, with the NVIDIA libraries it asks for. It also works on the processor.
var kitNVIDIA = []kitFile{
	{"https://download-r2.pytorch.org/whl/cu134/torch-2.16.0%2Bcu134-cp313-cp313-win_amd64.whl", "f5ab6f1b518b4b02fba00261402ee97585fe5edfedd986ab71f47625fafac718", 572493870},
	{"https://files.pythonhosted.org/packages/37/83/ee013fa8db80c6980d0775b3a27f82c29b3fa552da1b1f0a85fc9babaf56/cuda_pathfinder-1.10.0-py3-none-any.whl", "5eaf5aa3b8c921c4e4434b5e2118409fc3251b0198cd5fa42a6e24bbfac448c3", 64423},
	{"https://files.pythonhosted.org/packages/2f/5f/016d1ea09ce3a627e8b607068ba8c92696af5298fc34586069bf60067985/cuda_toolkit-13.4.3-py2.py3-none-any.whl", "c56be2a9f538653ef5b1aa27787ed046ea08afa10bd55e95335a35fd196ac14e", 2690},
	{"https://files.pythonhosted.org/packages/a3/df/f1246959833e2c437db8be3e5b477f66b87f8817821ed40de6c7561c9a36/nvidia_cublas-13.8.0.4-py3-none-win_amd64.whl", "8c5494423bb8a46822cb6b0cb95d7fa4be2d7b96a31155dff083839ec8297910", 423266897},
	{"https://files.pythonhosted.org/packages/d9/d4/c6786bb2b6ff9bf93f3b59d114931301fa9b8ac119a25a605e796a7cef86/nvidia_cuda_cupti-13.4.92-py3-none-win_amd64.whl", "81eddb302a6e0f6b02021a10af985b14187e6a8a9d9a5af4ac947064bae0a59b", 9008077},
	{"https://files.pythonhosted.org/packages/64/5b/aa91896f64444eff1dd7f189f4db05046c7f0ba08c0f531283c1c1aac581/nvidia_cuda_nvrtc-13.4.92-py3-none-win_amd64.whl", "6af7ac5372920f6a7a560d0699348560fe44cb52c1d722d6afd3119f8af948c4", 46972283},
	{"https://files.pythonhosted.org/packages/86/00/d5436004268f049214193659ebc36550b5ef3925c3d13b4cc980e13be6f5/nvidia_cuda_runtime-13.4.92-py3-none-win_amd64.whl", "08dca5e4aba480c2fd5b55075c0fa71b84ef9dcf0521f2d58baa14a803a7311c", 2778543},
	{"https://files.pythonhosted.org/packages/48/9c/26e6bdd31c97c389aa565b49c916be0dec17dd61dad6cd33fee286d1b946/nvidia_cudnn_cu13-9.28.1.4-py3-none-win_amd64.whl", "73d874c6bd8a1c75ca040228f77c4e163efe9bab3b65bd85914e2b7334ac68ee", 407065099},
	{"https://files.pythonhosted.org/packages/7b/cc/be7fe31058127336a66c88414a2ecc6beecf680baf85994a43eaf292b202/nvidia_cufft-12.4.0.43-py3-none-win_amd64.whl", "4ff7075f2d0b5f69291f70938d37a86ec632cbe5747184c74ba1f50f17accacc", 160953139},
	{"https://files.pythonhosted.org/packages/e2/d4/f59ab342b82ff05ff27d674acd470ba625d788bf71338f7da6c89669d6b9/nvidia_curand-10.4.4.72-py3-none-win_amd64.whl", "e0bce83e083ef25976ee74f59e8f067c15149a74538f1be6c2462e286e7c9c68", 56731059},
	{"https://files.pythonhosted.org/packages/c9/d5/7328b9d871a7f5bc3238cf15a4f2a8635d7aa8fe445215163dc0b60c4ca5/nvidia_cusolver-12.3.5.3-py3-none-win_amd64.whl", "43c33b50b5a8d254ad42ffe0300bbd56ba27a3303e9229be2cf298f3944ac47f", 261431963},
	{"https://files.pythonhosted.org/packages/85/f7/e0d0edefab227c9967df12484fd50e5586b9af86439f38354779c7086e8b/nvidia_cusparse-12.8.6.72-py3-none-win_amd64.whl", "013d3f83316431dd3338cf15141dd5420b24dffc6663fc083c053c8409fa3cb7", 168202645},
	{"https://files.pythonhosted.org/packages/b9/bd/c0841080fff5a356a16b553c3c2db2db50e69573add84ddf2f6bfccc1536/nvidia_cusparselt_cu13-0.8.1.post1-py3-none-win_amd64.whl", "5b226f9048b1c3c0c91f11fb7733721b611ff5c4d77b7ee6c578ec12a238cfd9", 156885164},
	{"https://files.pythonhosted.org/packages/8c/e0/386cbba6ed9cf24475c44c4e85275c5e3c07fdc7a398c5dc6468cacadb39/nvidia_nvjitlink-13.5.79-py3-none-win_amd64.whl", "999db16f69b485ca0ce1c81fbdd28a308137662d8f6585790ab75b49510c83b8", 42267627},
	{"https://files.pythonhosted.org/packages/eb/14/2b86eadef2a63da92836bf9121633a2f6699f9202869d88246604bbc52ac/nvidia_nvtx-13.4.92-py3-none-win_amd64.whl", "950ac7ef505bf98de96667baa22ce5780ed6448bc503fd4d775df8177fb90e0f", 143683},
}

func kitFiles(gpu bool) []kitFile {
	if gpu {
		return slices.Concat(kitBase, kitNVIDIA)
	}
	return slices.Concat(kitBase, kitCPU)
}

// kitMB is the size of the download.
func kitMB(gpu bool) int {
	n := int64(0)
	for _, f := range kitFiles(gpu) {
		n += f.Size
	}
	return int(n / 1e6)
}

// Python started this way leaves out the program's own folder, which "python3 in/x.py" is expected to look in.
const kitStart = `import os, sys
for a in sys.orig_argv[1:]:
    if a in ("-c", "-m"):
        sys.path.insert(0, "")
        break
    if not a.startswith("-"):
        sys.path.insert(0, os.path.dirname(os.path.abspath(a)))
        break
`

func (a *App) kitDir(gpu bool) string {
	return filepath.Join(a.toolsDir(), "python-"+kitVersion+map[bool]string{true: "-nvidia", false: "-cpu"}[gpu])
}

// kitPython is the Python to use, or empty when the kit isn't here. The NVIDIA kit does the processor's work too.
func (a *App) kitPython(gpu bool) string {
	for _, nv := range []bool{gpu, true} {
		if p := filepath.Join(a.kitDir(nv), "python.exe"); boxAvailable && fileSize(p) > 0 {
			return p
		}
	}
	return ""
}

// installKit downloads, checks and unpacks the kit. Callers must have the owner's explicit yes.
func (a *App) installKit(gpu bool, say func(string)) error {
	files := kitFiles(gpu)
	if err := os.MkdirAll(a.toolsDir(), 0o700); err != nil {
		return err
	}
	tmp, err := os.MkdirTemp(a.toolsDir(), "new-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	need := int64(1500) << 20 // unpacked, and the largest file beside it
	if gpu {
		need = 5000 << 20
	}
	if free := freeSpace(tmp); free > 0 && free < need {
		return fmt.Errorf("the training kit needs %d GB of free disk space", need>>30+1)
	}
	c := &counter{what: "the training kit", say: say}
	for _, f := range files {
		c.total += f.Size
	}
	out := filepath.Join(tmp, "out")
	site := filepath.Join(out, "Lib", "site-packages")
	for i, f := range files {
		zipPath := filepath.Join(tmp, "file.zip")
		if err := download(f.URL, zipPath, f.SHA, c); err != nil {
			return err
		}
		to, name := site, func(n string) string {
			if strings.Contains(n, ".data/") || !strings.Contains(n, "/") && strings.HasSuffix(n, ".pth") { // manuals, and start-up hooks nothing here needs
				return ""
			}
			return n
		}
		if i == 0 {
			to, name = out, func(n string) string { return n }
		} else if strings.Contains(f.URL, "/msvc_runtime-") {
			to, name = out, runtimeFile
		}
		if err := unzip(zipPath, to, 4<<30, name); err != nil {
			return err
		}
	}
	say("Finishing the training kit …")
	if err := os.WriteFile(filepath.Join(out, "python313._pth"), []byte("python313.zip\n.\nLib\\site-packages\nimport site\n"), 0o644); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(site, "sitecustomize.py"), []byte(kitStart), 0o644); err != nil {
		return err
	}
	if err := allow(out, allBoxes, "(RX)"); err != nil {
		return err
	}
	old, _ := filepath.Glob(filepath.Join(a.toolsDir(), "python-*")) // the smaller kit, and earlier versions
	for _, d := range old {
		if gpu || d != a.kitDir(true) {
			os.Rename(d, filepath.Join(tmp, filepath.Base(d))) // Windows refuses while a job uses it, so it stays whole
		}
	}
	return os.Rename(out, a.kitDir(gpu))
}

// runtimeFile puts Microsoft's files beside python.exe, where Windows looks first, and leaves the rest of that package out.
func runtimeFile(n string) string {
	if _, dll, ok := strings.Cut(n, ".data/data/"); ok && strings.HasSuffix(dll, ".dll") && !strings.Contains(dll, "/") {
		return dll
	}
	return ""
}

// boxKit says which kit the box needs for these images: "blender", "python", or "" when it cannot run them.
func boxKit(l Limits) string {
	if !boxAvailable || l.Workspace || len(l.Network) > 0 {
		return ""
	}
	kit := ""
	for _, i := range l.Images {
		k := map[string]string{imageBlender: "blender", imageML: "python", imageBase: "python"}[i]
		if k == "" || kit != "" && kit != k {
			return ""
		}
		kit = k
	}
	if kit == "python" && l.Model { // only talks to the owner's AI model; no program is run
		return ""
	}
	if kit == "" {
		return "blender"
	}
	return kit
}

func isPython(arg string) bool { return arg == "python3" || arg == "python" }
