#!/usr/bin/env python3
"""Rewrite a theme written as JSON, the form -theme and the studio took through v0.3.0,
as the EDN map undertone/play-theme takes.

    python3 examples/theme_json_to_edn.py title.json > title.edn

The JSON form spelled a lane as digits ("5004" for [5 0 0 4]) and a pulse as 0s and 1s, and
was either a list of grids or {"grids": [...], "then": "loop"}. Keys were read in any case.
"""
import json
import sys


def edn(theme):
    if isinstance(theme, list):
        theme = {"grids": theme}
    theme = {k.lower(): v for k, v in theme.items()}
    grids = []
    for g in theme.get("grids", []):
        g = {k.lower(): v for k, v in g.items()}
        keys = []
        for lane in ("lead", "bass"):
            if g.get(lane):
                keys.append(f":{lane} [{' '.join(g[lane])}]")
        if g.get("pulse"):
            keys.append(":pulse [" + " ".join("true" if c == "1" else "false" for c in g["pulse"]) + "]")
        if g.get("drums"):
            keys.append(":drums [" + " ".join(json.dumps(d) for d in g["drums"]) + "]")
        if g.get("bed"):
            keys.append(":bed true")
        if g.get("octave"):
            keys.append(f":octave {g['octave']}")
        for layers in ("generated", "arc", "varies"):
            if g.get(layers):
                # a layer is named in its namespace, :slot/drums, as play-theme reads it
                keys.append(f":{layers} [{' '.join(':slot/' + n.lower() for n in g[layers])}]")
        grids.append("{" + "\n          ".join(keys) + "}")
    then = theme.get("then") or "generate"
    return "{:grids [" + "\n         ".join(grids) + "]\n :then :" + then + "}"


if __name__ == "__main__":
    if len(sys.argv) != 2:
        sys.exit(__doc__)
    with open(sys.argv[1]) as f:
        print(edn(json.load(f)))
