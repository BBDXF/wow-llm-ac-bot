#!/usr/bin/env python3
"""Download the local speech models into this directory (stdlib only).

    python fetch_models.py                       # VAD + SenseVoice int8 (recognition)
    python fetch_models.py --tts                 # + TTS (default aishell3)
    python fetch_models.py --tts --tts-model fanchen-C

Models are NOT redistributed with this repo (see README.md). Existing files
are skipped, so re-running is cheap.
"""
import argparse
import os
import sys
import tarfile
import urllib.request

BASE = "https://github.com/k2-fsa/sherpa-onnx/releases/download"
ASR = f"{BASE}/asr-models"
TTS = f"{BASE}/tts-models"

VAD = (f"{ASR}/silero_vad.onnx", "silero_vad.onnx")
SENSE_VOICE = (f"{ASR}/sherpa-onnx-sense-voice-zh-en-ja-ko-yue-int8-2024-07-17.tar.bz2",
               "sherpa-onnx-sense-voice-zh-en-ja-ko-yue-int8-2024-07-17")
TTS_MODELS = {
    "aishell3": (f"{TTS}/vits-icefall-zh-aishell3.tar.bz2", "vits-icefall-zh-aishell3"),
    "fanchen-C": (f"{TTS}/vits-zh-hf-fanchen-C.tar.bz2", "vits-zh-hf-fanchen-C"),
}

HERE = os.path.dirname(os.path.abspath(__file__))


def download(url: str, dest: str) -> None:
    tmp = dest + ".part"

    def progress(blocks, block_size, total):
        if total > 0:
            pct = min(100, blocks * block_size * 100 // total)
            sys.stdout.write(f"\r  {pct:3d}%")
            sys.stdout.flush()

    urllib.request.urlretrieve(url, tmp, progress)
    sys.stdout.write("\n")
    os.replace(tmp, dest)


def fetch(url: str, name: str) -> None:
    target = os.path.join(HERE, name)
    if os.path.exists(target):
        print(f"skip   {name} (already there)")
        return
    print(f"fetch  {name}\n  {url}")
    if url.endswith(".tar.bz2"):
        archive = os.path.join(HERE, os.path.basename(url))
        download(url, archive)
        with tarfile.open(archive, "r:bz2") as tf:
            tf.extractall(HERE)
        os.remove(archive)
    else:
        download(url, target)
    print(f"done   {name}")


def main() -> int:
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--tts", action="store_true", help="also download a TTS model")
    ap.add_argument("--tts-model", default="aishell3", choices=sorted(TTS_MODELS), help="which TTS model (default aishell3)")
    args = ap.parse_args()

    fetch(*VAD)
    fetch(*SENSE_VOICE)
    if args.tts:
        fetch(*TTS_MODELS[args.tts_model])
    return 0


if __name__ == "__main__":
    sys.exit(main())
