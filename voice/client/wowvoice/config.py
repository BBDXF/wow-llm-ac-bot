"""wowvoice.yaml: loading, defaults and validation.

Lookup order when --config is not given: ./wowvoice.yaml (current directory),
then wowvoice.yaml next to wowvoice.exe. A missing file is fine (defaults are
used); an unreadable or invalid one is an error with a readable message.
"""
import copy
import os
import sys

import yaml

CONFIG_NAME = "wowvoice.yaml"

DEFAULTS = {
    "gateway": {
        "url": "http://127.0.0.1:8788",
        "user": "admin",
        "password": "wowllm",
    },
    "player": "",
    "target": {
        "start": "party",  # party | whisper
        "bot": "",
    },
}


class ConfigError(Exception):
    pass


def app_dir() -> str:
    """Directory of wowvoice.exe when frozen, else the current directory."""
    if getattr(sys, "frozen", False):
        return os.path.dirname(os.path.abspath(sys.executable))
    return os.getcwd()


def find_config(explicit: str = ""):
    if explicit:
        if not os.path.isfile(explicit):
            raise ConfigError(f"config file not found: {explicit}")
        return explicit
    for d in (os.getcwd(), app_dir()):
        p = os.path.join(d, CONFIG_NAME)
        if os.path.isfile(p):
            return p
    return None


def _merge(base: dict, over: dict, path: str = "") -> dict:
    out = copy.deepcopy(base)
    for key, val in over.items():
        if key not in out:
            raise ConfigError(f"unknown setting '{path}{key}' (typo?)")
        if isinstance(out[key], dict):
            if val is None:
                continue
            if not isinstance(val, dict):
                raise ConfigError(f"'{path}{key}' must be a section, got {type(val).__name__}")
            out[key] = _merge(out[key], val, f"{path}{key}.")
        else:
            if val is None:
                val = ""
            if not isinstance(val, str):
                val = str(val)
            out[key] = val.strip()
    return out


def load(path=None) -> dict:
    """Return the effective configuration (defaults overlaid with the file)."""
    cfg = copy.deepcopy(DEFAULTS)
    if path:
        try:
            with open(path, "r", encoding="utf-8-sig") as f:
                data = yaml.safe_load(f) or {}
        except (OSError, yaml.YAMLError) as e:
            raise ConfigError(f"cannot read {path}: {e}") from None
        if not isinstance(data, dict):
            raise ConfigError(f"{path}: the top level must be a mapping")
        cfg = _merge(cfg, data)
    if cfg["target"]["start"] not in ("party", "whisper"):
        raise ConfigError("target.start must be 'party' or 'whisper'")
    return cfg
