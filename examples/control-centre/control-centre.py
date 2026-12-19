#!/usr/bin/env python3
"""The backend of control-centre.toml.

It talks to spot in JSON, one message a line. To spot:
    {"protocol": 1}                          first of all
    {"publish": "volume", "data": 40}        a value, whenever it is another
    {"publish": "volume", "error": "..."}    it cannot be known now
    {"reply": 7, "data": null}               request 7 is done
    {"reply": 7, "error": "..."}             request 7 failed, and why
From spot:
    {"request": 7, "name": "set_volume", "args": ["45"]}
Print nothing else to stdout; stderr is free. It ends when stdin does.
"""
import glob
import json
import re
import subprocess
import sys
import threading

SINK = "@DEFAULT_AUDIO_SINK@"
write = threading.Lock()
told = {}


def say(message):
    with write:
        print(json.dumps(message), flush=True)


def publish(name, read):
    try:
        message = {"publish": name, "data": read()}
    except Exception as e:
        message = {"publish": name, "error": f"{name}: {e}"}
    if told.get(name) != message:
        told[name] = message
        say(message)


def run(*command):
    try:
        done = subprocess.run(command, capture_output=True, text=True, timeout=5, stdin=subprocess.DEVNULL)
    except FileNotFoundError:
        raise RuntimeError(f"{command[0]} is not installed")
    if done.returncode != 0:
        raise RuntimeError(done.stderr.strip() or f"{command[0]} failed")
    return done.stdout.strip()


def volume():  # "Volume: 0.40 [MUTED]"
    return round(float(run("wpctl", "get-volume", SINK).split()[1]) * 100)


def muted():
    return "MUTED" in run("wpctl", "get-volume", SINK)


def brightness():  # "intel_backlight,backlight,300,25%,1200"
    return int(run("brightnessctl", "--class=backlight", "-m").splitlines()[0].split(",")[3].rstrip("%"))


def profile():
    return run("powerprofilesctl", "get")


def battery():
    for path in sorted(glob.glob("/sys/class/power_supply/BAT*")):
        with open(path + "/capacity") as level, open(path + "/status") as status:
            return f"{level.read().strip()} %, {status.read().strip().lower()}"
    return "none"


def uptime():
    with open("/proc/uptime") as f:
        minutes = int(float(f.read().split()[0]) // 60)
    return f"{minutes // 1440} d {minutes // 60 % 24} h" if minutes >= 1440 else f"{minutes // 60} h {minutes % 60} min"


VALUES = {"volume": volume, "muted": muted, "brightness": brightness, "profile": profile, "battery": battery, "uptime": uptime}


def number(text, least, most):
    if not re.fullmatch(r"\d{1,3}(\.\d+)?", text):
        raise ValueError(f"{text!r} is not a number")
    return min(max(round(float(text)), least), most)


def set_volume(value):
    run("wpctl", "set-volume", SINK, f"{number(value, 0, 100)}%")


def set_muted(value):
    run("wpctl", "set-mute", SINK, "1" if value == "true" else "0")


def set_brightness(value):
    run("brightnessctl", "--class=backlight", "-q", "set", f"{number(value, 1, 100)}%")


def set_profile(value):
    if value not in ("power-saver", "balanced", "performance"):
        raise ValueError(f"no profile {value!r}")
    run("powerprofilesctl", "set", value)


# A request, and the value that is another after it.
REQUESTS = {
    "set_volume": (set_volume, "volume"),
    "set_muted": (set_muted, "muted"),
    "set_brightness": (set_brightness, "brightness"),
    "set_profile": (set_profile, "profile"),
}


def look():
    """What is changed elsewhere (a key, another program) shows within two seconds."""
    while True:
        for name, read in VALUES.items():
            publish(name, read)
        threading.Event().wait(2)


say({"protocol": 1})
threading.Thread(target=look, daemon=True).start()
for line in sys.stdin:
    asked = json.loads(line)
    if "request" not in asked:
        continue  # of a later spot
    try:
        change, value = REQUESTS[asked["name"]]
        change(*asked["args"])
        publish(value, VALUES[value])
        say({"reply": asked["request"]})
    except KeyError:
        say({"reply": asked["request"], "error": f"there is no request {asked['name']}"})
    except Exception as e:
        say({"reply": asked["request"], "error": str(e)})
