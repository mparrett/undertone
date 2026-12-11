# Layers as data

A proposal, not yet built, written 2026-12-10. It describes how the
generator's six layers could be data a mood carries, instead of the Go code in
`drawPattern` (`engine/engine.go`), while every built-in mood keeps playing
exactly what it plays now. `engine/` is the source of truth for what exists;
this is what we mean to change and in what order.

## Why

A palette already makes a layer's *sound* data: a game can register a patch and
put it in any slot. What a layer *plays* is still code. The drone holds the
chord's root an octave down, the pad strikes on rows 0 and 8, the air plays MIDI
note 45 every other pattern, and the pulse beats on rows 0 and 8 and fills in
with tension. A game that wants its pad to hold, its air to follow the harmony,
or a seventh kind of motion has to change the engine.

Every one of those behaviours is a handful of numbers around a few operations,
the same split a patch already has: units are code, and a patch is data that
composes them. This proposal gives layers that split.

## The model

| level | data | operations (code) |
|---|---|---|
| patch | a stack of units | `env`, `osc`, `svf`, `mul`, `out`, … |
| layer | steps: rows, chances, pitch sources, gates, gains | pitch from the chord, a fixed note, a walk from the previous note |
| memory | which layers remember, how often they change | repeat, vary, redraw, home |
| arc | sections, which layers leave, each section's colour | build, hold, thin, break, return |
| mood | curves over level and tension, palette, tempo, scale | derive, in one place |

Operations are written in Go once. Anything composed from them is data, so new
behaviour built from existing operations never needs engine code, and a new
operation (an arpeggio, say) is written once and is then data for every game.

### Layers stay six, in fixed positions

The number of layers does not change: drone, fifth, pad, lead, air and pulse,
plus bass, which only a grid writes. A layer's position is its identity, which
is what its meter, mute, scope row, palette slot and arc role hang on. Each
layer also carries a `:name`, which the built-in moods leave as today's, so a
palette, a mood and the arc read as they do now. A game may rename a position
(`:hum`) and give it any steps; the studio shows that name.

### A layer is a step pattern

One shape covers all four of today's generated rules. Each pattern (16 rows),
a layer plays the steps that sound:

```clojure
{:row 0 :chance 1 :pitch {:from :chord :tones [0] :octave -1} :gate 16 :gain 1}
```

- `:row`: which of the 16 rows.
- `:chance`: the probability the step sounds; 1 when left out.
- `:pitch`: where the note comes from:
  - `{:from :chord :interval i :octave o}`: a fixed distance from the chord;
  - `{:from :chord :tones [0 2 4]}`: one of the chord's stacked tones, drawn;
  - `{:note 45}`: a fixed MIDI note that ignores the harmony;
  - `{:from :previous :move [-2 2] :range [lo hi]}`: a walk in scale steps
    from the layer's last note (the lead's rule).
- `:gate`: how many rows the note rings.
- `:gain`: a multiplier on the layer's gain.

A layer also has:

- `:gain`: its level;
- `:on`: a threshold below which it is silent and draws nothing;
- `:every`: plays only every *n*th pattern;
- `:memory`: whether its line is remembered (below).

### Any number can be a knob, and a knob can be a curve

Any number in a layer, whether a chance, an interval, a gain or a threshold,
is either a constant or the name of a **knob**: a field the layer reads from
`Params`. A mood gives each knob a curve over level and tension, written the
way its lines already are, and the derivation resolves it:

```clojure
;; in a layer
:interval -5                 ; fixed
:interval :fifth-offset      ; a knob
;; in the mood
:knobs {:fifth-offset {:base -5 :tension -2}}   ; slides as tension rises
```

Today's knobs (`FifthOffset`, `PulseGain`, `PadDensity`, `LeadDensity`) keep
their names and their place in `Params`, so the settings a host sends after the
derivation (`pulse-gain`, `pad-density`, `lead-density`) and a raw
`SetParameters` still win over the mood's curve, as they do now. A mood may
add knobs of its own for layers it defines; those are new `Params` entries a
host can set too. Curves are resolved where level and tension are resolved now,
in the derivation. The synth still sees only numbers.

Named signals that one layer definition reads across many moods
(`:gain :mood/calm`) are a later extension of the same idea. Nothing here
depends on them.

### Today's layers, written as steps

```clojure
[{:name :drone :on :drone-gain :gain :drone-gain
  :steps [{:row 0 :pitch {:from :chord :octave -1} :gate 16}]}
 {:name :fifth :on :fifth-gain :gain :fifth-gain
  :steps [{:row 0 :pitch {:from :chord :interval :fifth-offset} :gate 16}]}
 {:name :pad :memory true
  :steps [{:row 0 :chance :pad-density :pitch {:from :chord :tones [0 2 4]} :gate 6 :gain 0.7}
          {:row 8 :chance :pad-density :pitch {:from :chord :tones [0 2 4]} :gate 6 :gain 0.7}]}
 {:name :lead :memory true
  :start {:from :chord :tones :random-octave-up}
  :steps [{:rows :all :chance :lead-density :pitch {:from :previous :move [-2 2] :range [3 :2oct+3]}}]}
 {:name :air :every 2 :gain :air-gain
  :steps [{:row 0 :pitch {:note 45} :gate 10}]}
 {:name :pulse :on :pulse-gain :gain {:knob :pulse-gain :times 0.45 :plus 0.35}
  :steps [{:row 0  :pitch {:from :chord :octave -2} :gate 1}
          {:row 8  :pitch {:from :chord :octave -2} :gate 1}
          {:row 4  :chance :pulse-gain :gain 0.8 :pitch {:from :chord :octave -2} :gate 1}
          {:row 12 :chance :pulse-gain :gain 0.8 :pitch {:from :chord :octave -2} :gate 1}
          {:row 6  :chance {:knob :pulse-gain :minus 0.7 :times 2} :on {:knob :pulse-gain :above 0.7} :gain 0.5 :pitch {:from :chord :octave -1} :gate 1}
          {:row 14 :chance {:knob :pulse-gain :minus 0.7 :times 2} :on {:knob :pulse-gain :above 0.7} :gain 0.5 :pitch {:from :chord :octave -1} :gate 1}]}]
```

The keywords are today's knobs, by their settings' names. The pulse also does a
little arithmetic on its knob (its gain is 0.35 + 0.45 × `pulse-gain`, its
accents' chance (`pulse-gain` − 0.7) × 2), written here as `{:knob … :times …}`;
that form, and the lead's shape (`:start`, `:rows :all`), are the least settled
parts.

### Memory is a transform over past patterns

`engine/motif.go` already remembers the lead's and the pad's lines:

- it keeps one line per chord of the phrase's chord cycle, so a repeated line
  comes back over the chord it was first played on;
- at each pattern boundary it picks an operation:
  - **repeat** the remembered line;
  - **vary** it, changing one thing: for the lead, a note toward its density;
    for the pad, a strike in, out or revoiced;
  - **redraw** it fresh;
  - **home**, bringing back the phrase's first statement on a return.
- the odds are the mood's restlessness, scaled by the section and rising with
  tension, and its leap share for redraws.

In this model, any layer may set `:memory`, and the operations above are
memory's units. Vary's per-layer meaning (a note, a strike) becomes the
operation applied to a step pattern: one step in or out, or one step's pitch
redrawn. A drone that keeps its chord cycle, or a pulse that repeats its fills,
becomes a setting.

### The arc

The arc's sections already name layers to drop (`Drop` in `engine/motif.go`) and
colour each section. They keep doing so by position, through the layer's name.
Making the sections themselves data is out of scope here.

### Where it lives

The layers belong to the **mood**. A rule decides when and which notes play, and
that is arrangement, which is the mood's job. A palette stays pure sound: which
patch each position uses. A mood that names no layers plays the built-in six.

## Determinism

A seed's music must not change: a saved game's seed and depth have to keep
sounding the same. Every layer draws from one random stream per pattern, in a
fixed order, so the data has to reproduce the draws exactly, not just the
notes. Today's draws, in order:

1. the chord: one `n(4)`, always;
2. the pad: per strike, one `f()` for its chance, and one `n(3)` for its tone if
   it sounds;
3. the lead: one `n(n)` for its start, then per row one `f()` for its chance and
   one `n(5)` for its move if it sounds. It draws even when the mood has no
   lead, so the pulse after it is unchanged;
4. the pulse: nothing below its threshold; otherwise one `f()` per fill, and one
   per accent only above 0.7;
5. the drone, the fifth and the air draw nothing.

So the interpreter's rules are:

- whether a step draws is fixed by how it is written, never by the value it
  resolves to: a step with no `:chance`, or a literal 1, draws nothing; a step
  whose chance is a knob draws one `f()` every time, even when the knob is 1, 0
  or above 1 (a host may set `pulse-gain` up to 4). At full tension the pulse's
  fills resolve to chance 1 and must still draw, or the accents after them
  read other numbers;
- a drawn pitch draws only if the step sounds;
- a layer below its `:on` threshold draws nothing at all;
- layers draw in position order;
- the lead draws its walk even when the mood has no lead, as today, so the
  layers after it draw the same numbers.

Memory keeps its own stream, keyed by seed and pattern, as it does now.

**Floats have to match too.** The pattern builder's gains contain products Go
may fuse into multiply-adds on arm64 (see the README's Determinism section), so
the interpreter must compute them in the same form as `drawPattern` does, or
arm64 renders shift in the last bit. Today's pins cover the derivation
(`derive.golden`) and one-shot renders (`render.golden`), not the generator's
patterns, so the first slice adds that pin.

## Slices

1. **Pin the generator.** A golden of drawn patterns (every row's note, gain
   bits, gate and patch) for every built-in mood over seeds, levels and
   tensions, with memory and phrasing on, written per architecture. It also
   covers knobs a host overrides after the derivation, at their edges: a
   density at 0 and at 1, `pulse-gain` at full tension and above 1. It lands
   before any change, so every later slice is checked against it.
2. **Interpret built-in data.** `drawPattern` runs the six layers from Go
   values in the step shape, built from today's numbers, and the golden passes
   unchanged. Nothing new is public yet.
3. **Knobs.** A step's numbers may name knobs, and a mood may give its own
   knobs curves, resolved in the derivation. The built-in knobs keep their
   `Params` fields and their curves, and host settings still override them.
   The golden is unchanged, and `derive.golden` too.
4. **Expose it.** `MoodSpec` gains `:layers`, read by `score` (so lg, JS and EDN
   read it alike), validated like every spec, with `letgo/parity_test.go`
   updated. A mood without `:layers` plays the built-ins.
5. **Memory for any layer.** `:memory` on any layer, with vary defined on step
   patterns. The lead's and the pad's behaviour are unchanged, and the golden
   proves it.
6. **The studio.** A layer's steps shown and edited, beside its palette slot.
7. **The glossary.** It gains *layer*, *slot* and *step*. *Track* updates to
   seven, bass included. The bed is split into the generator's sustained layers
   under a grid (the glossary's sense) and everything the mood plays (the
   studio's). *Layer* already names the architecture diagrams' tiers (game,
   sequencer, VM, buses, output), so the entry says which is meant.

## Open questions

- **The lead's start and range.** It starts at a random degree an octave above
  the chord and walks inside a two-octave window, counted in the scale's own
  tones. Should it get a richer pitch source, or keep its walk as one built-in
  step kind?
- **Vary on arbitrary steps.** For the lead and the pad, vary moves toward the
  layer's density. Is that the right default for every layer, or does each
  layer name its own vary?
- **Named signals.** Inline curves come first. When do layers want to read
  signals a mood or a game names, so one layer definition serves many moods?
- **Bass.** Grids write it and the generator does not. Should a mood be able to
  give it generated steps like any other layer?
