# Vision

undertone gives a game sound from the first commit: ambience that drifts with the
state of the world, and the one-shots every game needs, with no asset library. It
is synthesized end to end, from a seed and a handful of knobs.

## The idea

A piece of undertone music is grown, not played back. Four things make it:

| | In undertone | Changes |
|---|---|---|
| The species | A mood, and anything authored or brought in: palettes, themes, grids | When someone writes it |
| The individual | The seed | Never: it is the piece's identity |
| The environment | What the driver sends: level, tension | Moment to moment |
| The living thing | The sound | Always |

A mood says what kind of creature this is. The seed picks one among all that mood
could produce, which is why two seeds of one mood sound like siblings. The
environment presses on it, and the settings the engine reads are what that pressure
brings out. The same seed raised in the same environment is the same piece, bit for
bit.

## Who it is for

Games first. The engine is plain Go and imports nothing from let-go, so any Go game
can use it. let-go is the first-class way in: the `undertone` namespace needs no
generated interop, the mood derivation is written in lg as well as Go, and moods are
data a game can bring and change.

The same engine is a good instrument for ambient, electronic and atmospheric music
on its own: a score, or music to work to. A seed and a mood give an endless piece,
and a few numbers steer it. That use is welcome and should keep working. It does not
set the roadmap; a game does.

## Where it sits

| Layer | Owns |
|---|---|
| let-go's audio seam | getting samples to the speakers, natively and on the web; the write-only rule |
| undertone | the synth, the sequencer, moods, one-shots, the knobs, the lg binding |
| the game | turning its world into knobs and events (tension from health and nearby enemies) |

let-go's seam landed natively in 2026-10 (nooga/let-go#1089, #1107), and an lg
host built with `-tags audio_oto` plays undertone through it. Its browser
backend followed (#1112), and an `lg -w -w-audio` bundle plays undertone
through that. undertone still carries its own output where the seam doesn't
reach: an oto player for Go games without let-go and untagged hosts, and a
WebAudio worklet for Go pages and bundles built without `-w-audio`.

## What it does

- **Ambience that drifts.** A mood is a palette of patches and a set of lines in
  level, and tension works the same way in every mood: tempo up, a pulse fading in,
  the harmony souring, the calm layers thinning, and the drums pushing harder. A
  game moves the knobs and the music follows, never the same twice.
- **One-shots.** Footsteps, hits, pickups and the rest, pitched in the music's key
  when they should be, from a small voice pool that never disturbs the score. A game
  can register its own.
- **Music, two ways.** Adaptive is the default. Authored is for when a game wants a
  particular tune, such as a title theme, a boss phrase or a jingle. Both use the
  same synth and patches, so they sound like one game.
- **Room to grow.** The synth and sequencer underneath are general enough for music
  and sound design beyond games, and may become more modular over time. Today the
  base is ambience and sfx.

## Who drives it

A few numbers and events steer the music, and anything can send them: a game, a
person at a REPL or a keyboard, a sensor on a mushroom bed. A game is the driver
undertone is designed around, so a game's needs settle a trade-off. The others are
welcome, and should keep working.

The edges stay open: controls come in, and notes and audio go out. Features for the
other drivers (a piano roll, a plugin format, a sensor protocol) belong on their side
of the edge.

## Not undertone

- **A DAW.** undertone does not arrange, mix or master a finished track, and its
  designer and grid stay small. It does talk to tools that do: notes go out as MIDI,
  live or to a file, audio goes out as WAV, and a melody written elsewhere can come
  in as a theme.
- **Recordings or an asset pipeline**, for now. Every sound starts as a patch. That
  leaves room, one day, for undertone to play back its own output: a buffer it
  rendered, read by a patch to feed back, chop or process. Such a buffer comes from
  the seed like everything else, so the same seed still gives the same piece. Audio
  recorded elsewhere is what stays out.
- **Positional audio**, for now. Stereo pan only.

## Decided

As of 2026-10-18:

- **xsofy is the target.** It needs a handful of moods, tension driving them,
  one-shots, and authored themes and an outro. tesserae and phosphene are the lab
  that prepares for it.
- **Moods are data.** A mood is a set of lines in level; tension works the same in
  every mood, so a game brings or edits lines, not code. One tension drives one
  mood at a time.
- **Authored music both replaces and layers.** Replacing comes first: a title
  theme, an outro. A grid already does both for one pattern (`Bed` keeps the
  generated drone and pad underneath); a theme needs several patterns, a way to
  play once and hand back or stop, and a way in from lg.
- **Every change says which clock it lands on.** A designer tuning a mood, or a
  game switching scenes, can hear a change within about one output buffer; the
  default waits for the pattern. As of 2026-12-02:

  | What changes | When it is heard |
  |---|---|
  | A one-shot is fired | Within about 3 ms |
  | Music or sfx gain | At once, glided: 50 ms unless the seconds are given |
  | Settings sent with `set-parameters-now` | Within about 3 ms: the rest of the pattern is redrawn and each note crossfades over about 5 ms |
  | Settings sent with `set-parameters` | The next pattern, about 7 s away at 66 BPM |
  | A note edited in a grid | The next row |
  | A theme started | Within about 3 ms, from its first grid |
  | A theme revised | The next row, grid or loop, as asked |
  | A theme ended | After the grids, bars or rows asked for |
- **undertone proposes let-go's audio seam.** It brings output; phosphene brings
  input and a playback clock to sync against.
- **Structure follows need, in both directions.** The layers (knobs, sequencer,
  render, output) are a way to think about undertone, not a list of types to build.
  A layer becomes its own type when a second user, duplicated knowledge, or caller
  complexity calls for it. Two things become one when they turn out to be the same
  idea. A spike that adds a second path beside an existing one says so, and names
  what would merge them. [`docs/architecture/`](docs/architecture/) has the layers as they
  stand ([current](docs/architecture/current/diagram.png)) and with each issue
  placed where it lands ([decided](docs/architecture/decided/diagram.png)),
  drawn with agent-diagrams from the `diagram-state.json` beside each.

## Open

- Whether an authored piece still answers to tension.
- What level means across games: its range, and how a game's own number (a depth, an
  elevation, a character level) maps to a mood and a place in it.
- Whether tension is one number or two (how much is happening, and how threatening
  it is), and whether relief is a state or a moment. One number has run out of
  range: stealth and a fight land on the same value and want opposite music, the
  games it serves want different things from it, and one already shapes its own
  tension curve in lg. Structure follows need, so a new axis is added for a case
  that needs it, and no further.

## Where it came from

It grew out of xsofy's search for an audio seam: a GL spike led back to ebiten, and
ebiten to oto, a Go audio output that works natively and in wasm. At about the same
time [Overtone](https://github.com/overtone/overtone) and
[Sointu](https://github.com/vsariola/sointu) came into my awareness. undertone took
Sointu's shape (a tiny per-sample VM of synth units, driven by a tracker) and
Overtone's split: lg is the control language, and Go makes the samples.
