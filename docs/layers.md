# Layers as data

A proposal, not yet built, written 2026-12-10 and revised 2026-12-11 after a
review against the code. It describes how the generator's six layers could be
data a mood carries, instead of the Go code in `drawPattern`
(`engine/engine.go`), while every built-in mood keeps playing exactly what it
plays now. `engine/` is the source of truth for what exists; this is what we
mean to change and in what order.

## Why

A palette already makes a layer's *sound* data: a game can register a patch and
put it in any slot. What a layer *plays* is still code. The drone holds the
chord's root an octave down, the pad strikes on rows 0 and 8, the air plays MIDI
note 45 every other pattern, and the pulse beats on rows 0 and 8 and fills in
with tension. A game that wants its pad to hold, its air to follow the harmony,
a counter-melody or an arpeggio has to change the engine.

Every one of those behaviours is a handful of numbers around a few operations,
the same split a patch already has: units are code, and a patch is data that
composes them. This proposal gives layers that split, so new arrangements can
be tried as data, without engine changes, and thrown away as easily.

## The model

| level | data | operations (code) |
|---|---|---|
| patch | a stack of units | `env`, `osc`, `svf`, `mul`, `out`, … |
| layer | steps: rows, chances, pitch sources, gates, gains | pitch from the chord, a fixed note, a walk from the previous note |
| memory | which layers remember, and their vary policy | repeat, vary, redraw, home |
| arc | sections, which layers leave, each section's colour | build, hold, thin, break, return |
| mood | curves over level and tension, palette, tempo, scale | derive, in one place |

Operations are written in Go once. Anything composed from them is data, so new
behaviour built from existing operations never needs engine code, and a new
operation (an arpeggio, say) is written once and is then data for every game.

### Layers stay six, in fixed slots

The number of layers does not change: drone, fifth, pad, lead, air and pulse,
plus bass, which only a grid writes, and the drums. A slot's canonical name
(`:drone`, `:pad`, …) is its identity, and much already hangs on it: its meter,
mute, scope row and palette slot; the layer bit a grid's `Generated`, `Arc` and
`Varies` name (`engine/grid.go`); the arc's `Drop` list; and, for the drone,
fifth, pad and air, `BedLayers`, which gives the slot its 0.75 gain under a
grid and its resume when a grid hands it back mid-pattern. All of that keeps
following the slot whatever its steps play, so a once-sustained slot made
rhythmic keeps its bed handling.

A game may give a slot a display `:label` (`:hum`), which the studio shows. The
label never replaces the canonical name, so existing grids, mute maps and
settings keep working.

### A layer is a step pattern

One shape covers all four of today's generated rules. Each pattern (16 rows),
a layer runs its steps in the order they are written:

```clojure
{:row 0 :chance 1 :pitch {:from :chord :tones [0] :octave -1} :gate 16 :gain 1}
```

- `:row`: which of the 16 rows.
- `:chance`: the probability the step sounds; 1 when left out.
- `:pitch`: where the note comes from:
  - `{:from :chord :interval i :octave o}`: a fixed distance from the chord;
  - `{:from :chord :tones [0 2 4]}`: one of the chord's stacked tones, drawn;
  - `{:note 45}`: a fixed MIDI note, 1..127, that ignores the harmony;
  - `{:from :previous :move [-2 2] :range [lo hi]}`: a walk in scale steps
    from the layer's last note (the lead's rule).
- `:gate`: how many rows the note rings.
- `:gain`: a multiplier on the layer's gain.
- `:on`: a guard on the step alone; when it fails the step is silent and
  draws nothing, chance included (the pulse's accents draw only above 0.7).

The order steps are written in is the order they run and draw, which is not
always row order: today's pulse draws its fills on rows 4 and 12 before its
accents on rows 6 and 14. Sorting steps by row would hand one step another's
random number.

A layer also has:

- `:gain`: its level;
- `:on`: a guard; when it fails, the layer is silent and draws nothing. The
  built-in drone, fifth and pulse sound only when their gain is strictly above
  0.01, and the air has no guard at all: it writes its note even at gain 0;
- `:every`: plays only every *n*th pattern;
- `:memory`: whether its line is remembered (below).

A step's output is a *line* (a degree or a fixed note, per row), not a finished
note. A separate voicing stage turns lines into notes against the current
chord, scale, patch and trims, as `lines.voice` does for the lead and pad
today. Memory works on lines, so a remembered line is revoiced when it comes
back.

### Any number can be a knob, and a knob can be a curve

Any number in a layer, whether a chance, an interval, a gain or a threshold,
is either a constant or the name of a **knob**: a field the layer reads from
`Params` when the pattern is drawn. A mood gives each knob a curve over level
and tension, written the way its lines already are, and the derivation
resolves it into that field:

```clojure
;; in a layer
:interval -5                 ; fixed
:interval :fifth-offset      ; a knob
;; in the mood
:knobs {:fifth-offset {:base -5 :tension -2}}   ; slides as tension rises
```

Today's knobs (`FifthOffset`, `PulseGain`, `PadDensity`, `LeadDensity`) keep
their names and their place in `Params`. Layers read the field, not a value
baked in at derivation, so the settings a host sends afterwards (`pulse-gain`,
`fifth-offset`, `pad-density`, `lead-density`) and a raw `SetParameters` still
win over the mood's curve, and a glide still moves them, as now. A mood may
add knobs of its own for layers it defines; those are new `Params` entries a
host can set too. The synth still sees only numbers.

Two things the settings path needs before custom knobs ship:

- the `:mood` setting derives a throwaway seed-1 mood for its palette
  (`score/settings.go`), so it cannot supply a mood's own knobs at the host's
  actual seed and level;
- loading a mood's layers has to say what it replaces: a partial settings map
  keeps the layers playing, and a mood's full derived map, from a mood with no
  layers of its own, puts the built-ins back.

Named signals that one layer definition reads across many moods
(`:gain :mood/calm`) are a later extension of the same idea. Nothing here
depends on them.

### Today's layers, written as steps

A sketch of today's rules in the step shape. It is simplified where the note
after the list says so; the interpreter in slice 2 has to match the code, not
this sketch.

```clojure
[{:name :drone :on {:knob :drone-gain :above 0.01} :gain :drone-gain
  :steps [{:row 0 :pitch {:from :chord :octave -1} :gate 16}]}
 {:name :fifth :on {:knob :fifth-gain :above 0.01} :gain :fifth-gain
  :steps [{:row 0 :pitch {:from :chord :interval :fifth-offset} :gate 16}]}
 {:name :pad :memory true
  :steps [{:row 0 :chance :pad-density :pitch {:from :chord :tones [0 2 4]} :gate 6 :gain 0.7}
          {:row 8 :chance :pad-density :pitch {:from :chord :tones [0 2 4]} :gate 6 :gain 0.7}]}
 {:name :lead :memory true
  :start {:from :scale :index :random-octave-up}
  :steps [{:rows :all :chance :lead-density :pitch {:from :previous :move [-2 2] :range [3 :2oct+3]}}]}
 {:name :air :every 2 :gain :air-gain
  :steps [{:row 0 :pitch {:note 45} :gate 10}]}
 {:name :pulse :on {:knob :pulse-gain :above 0.01} :gain {:knob :pulse-gain :times 0.45 :plus 0.35}
  :steps [{:row 0  :pitch {:from :chord :octave -2} :gate 1}
          {:row 8  :pitch {:from :chord :octave -2} :gate 1}
          {:row 4  :chance :pulse-gain :gain 0.8 :pitch {:from :chord :octave -2} :gate 1}
          {:row 12 :chance :pulse-gain :gain 0.8 :pitch {:from :chord :octave -2} :gate 1}
          {:row 6  :chance {:knob :pulse-gain :minus 0.7 :times 2} :on {:knob :pulse-gain :above 0.7} :gain 0.5 :pitch {:from :chord :octave -1} :gate 1}
          {:row 14 :chance {:knob :pulse-gain :minus 0.7 :times 2} :on {:knob :pulse-gain :above 0.7} :gain 0.5 :pitch {:from :chord :octave -1} :gate 1}]}]
```

The keywords are today's knobs, by their settings' names. Where the sketch is
simplified:

- **Gains** are multiplied by the mood's and the host's trims (`PadDB`,
  `MoodPadDB`, …) in voicing; the pad's 0.7 is its base.
- **The lead's start** is a uniform scale index `n + n(n)`, `n` the scale's
  length, and its first sounded row moves before it plays. Voicing adds
  `LeadLift` semitones and uses `LeadGate`, the palette's lead patch and a gain
  of 0.55 × the instrument's level × the trims.
- **The fifth's interval** is `FifthOffset`, which the derivation steps in
  bands (at tension 0.4 and 0.75) rather than sliding; the curve in the knob
  example above is an illustration, not today's rule.
- **The pulse's arithmetic** (its gain 0.35 + 0.45 × `pulse-gain`, its accents'
  chance (`pulse-gain` − 0.7) × 2) is written as `{:knob … :times …}`; that
  form and the lead's shape (`:start`, `:rows :all`) are the least settled
  parts.

### Memory is a transform over past lines

`engine/motif.go` already remembers the lead's and the pad's lines:

- it keeps one line per **slot** of the phrase's chord cycle, so two slots on
  the same chord can carry different lines. A slot's chord can change (chord
  drift, a churned cycle carrying its lines forward), and the line is revoiced
  against whatever chord the slot has. A lead a grid wrote and lets memory vary
  is kept by its grid instead;
- at each pattern boundary it decides what the line does:
  - a slot's first visit states a fresh line, with no roll;
  - **repeat** the remembered line;
  - **vary** it. The lead may shift, add or drop a note, rotate the line,
    invert a step or move a note an octave, biased toward its density (for a
    written lead, toward its written note count). The pad picks one of its two
    strikes and leaves it, or moves it in, out or to a different tone;
  - **redraw** it fresh;
  - **home**, restoring the phrase's first statement on a return, which
    `ReturnDrift` may then vary;
- the odds are the mood's restlessness, scaled by the section and rising with
  tension, and its leap share for redraws.

In this model, any layer may set `:memory`, with a vary **policy** it names.
The lead's and the pad's are two policies kept as they are; repeat and redraw
apply to any layer; a generic step edit (one step in or out, or one step's
pitch redrawn) comes only once its eligible steps and its target are defined,
because a sustained drone and a chancy pulse do not want the same edit. A
drone that keeps its chord cycle, or a pulse that repeats its fills, becomes a
setting.

The pad's shade interacts with memory in a way a policy has to keep: without
memory, a positive shade adds row 8 only if row 0 sounded; with memory, it can
add row 8 alone. And switching a mood's layers while memory is on needs a rule
for the remembered lines, as toggling phrasing or memory resets them today.

### The arc

The arc's sections take layers out through `Phrasing.Drop`, one ordered list
of layer bits: build restores the list last-listed first, thin softens the
first two by different amounts, break softens the whole list, `Ease` sets the
depth, and the drums are spared from tension 0.5 up. It reads the slot's layer
bit, so it works unchanged whatever a slot's steps play. Making the sections
themselves data is out of scope here.

A fresh arc opens at the hold, so a host that starts the music hears all of
it at once. The build is played only for a phrasing with `Build` set
(`:build true`), on a fresh arc or when the request is newly made mid-music.

### Where it lives

The layers belong to the **mood**. A rule decides when and which notes play, and
that is arrangement, which is the mood's job. A palette stays pure sound: which
patch each slot uses. A mood that names no layers plays the built-in six.

### Bounds

A mood is data a game or a player writes, so the program is checked and
compiled before the audio thread sees it: names resolved to fields, steps
expanded, and counts capped (steps per layer, candidates per row, nested
arithmetic). Rows, periods, tone indices and gates are validated, two steps on
one slot's row have a defined winner, and a gate that runs past the pattern's
end is either cut there or defined, since redraws and the bed resume look only
inside one pattern. Nothing is allocated or looked up by name while drawing,
including on an `AtOnce` redraw or a glide.

## Determinism

A seed's music must not change: a saved game's seed and depth have to keep
sounding the same. Every layer draws from one random stream per pattern, in a
fixed order, so the data has to reproduce the draws exactly, not just the
notes. Today's draws, in order:

1. the chord: one `n(4)`, taken even when memory supplies the chord;
2. the pad: at rows 0 then 8, one `f()` for its chance, and one `n(3)` for its
   tone if it sounds;
3. the lead: one `n(n)` for its start, then for rows 0 to 15 one `f()` for its
   chance and one `n(5)` for its move if it sounds. It draws even when the mood
   has no lead, so the pulse after it is unchanged;
4. the pulse: nothing at or below 0.01; otherwise its base hits on rows 0 and 8
   draw nothing, its fills on rows 4 and 12 one `f()` each, then its accents on
   rows 6 and 14 one each, only above 0.7;
5. the drone, the fifth and the air draw nothing.

So the interpreter's rules are:

- steps run and draw in written order, not row order;
- whether a step that passes its guard draws is fixed by how it is written,
  never by the value it resolves to: a step with no `:chance`, or a literal 1, draws nothing; a step
  whose chance is a knob draws one `f()` every time, even when the knob is 1, 0
  or above 1 (nothing caps `pulse-gain` at 1). At full tension the pulse's
  fills resolve to chance 1 and must still draw, or the accents after them
  read other numbers. Folding a chance of 1 out of the program, or skipping a
  slot a grid overwrites, would shift every draw after it;
- a drawn pitch draws only if the step sounds;
- a step's `:on` guard is checked before its chance: when it fails the step
  draws nothing;
- a layer whose `:on` guard fails draws nothing at all;
- layers draw in slot order;
- the lead draws its walk even when the mood has no lead, or a host sets
  `:lead :none`, as today, so the layers after it draw the same numbers.

Memory draws from its own streams, keyed by seed and pattern: on a decision,
the lead and then the pad share one, the lead's mutation draws coming first,
and phrase planning, chord drift and cycle churn take further salted draws.

**Floats have to match too.** The pattern builder's gains contain products Go
may fuse into multiply-adds on arm64 (see the README's Determinism section), so
splitting `0.35 + 0.45 × pulse-gain` into separate interpreter operations can
round differently. The built-in layers keep their native expressions where
data would compute them another way. **Patches keep their identity**:
`samePatch` compares a patch's first unit by address, so a rebuilt copy of an
identical patch retriggers a voice; the built-ins keep pointing at the palette's
tables.

Today's pins don't cover the generator's patterns. `derive.golden` pins chosen
derived values for two moods; `render.golden` pins aggregate measurements of
one-shot renders, bare mood beds and an arc's opening build, within tolerances, so it
cannot show a bitwise change. The first slice adds that pin.

## Slices

1. **Pin the generator.** A golden written per architecture (arm64 and amd64
   at least, captured from today's code before anything changes), in three
   parts:
   - **traces**: per pattern, the chord, the lead's and pad's lines, the
     voiced rows, and the rows after grid ownership, feel and the arc: each
     row's note, gain bits, gate and patch identity. Targeted cases assert draw
     counts, including chances at and above 1, since a skipped last draw can
     leave every row the same. A short PCM hash through `Synth.Read` backs the
     sample-for-sample promise;
   - **edges**: every built-in mood over seeds and levels, picked to hit odd
     and even patterns, forced chords, five- and seven-tone scales, a positive
     fifth offset, each lead instrument, a mood with no lead, `:lead :none`
     with lead density up, densities at 0, 1 and above 1, drone, fifth and
     pulse gain at and just above 0.01, pulse gain around 0.7, at 1 and above
     1. Both raw `Params` and the derive → settings → synth path;
   - **sequences**: memory and phrasing each alone and together, long enough
     to hit fresh, repeat, vary, redraw, home, chord drift, break and a
     tension-suppressed break; a written lead with `Varies` and with `Arc`; a
     mid-pattern bed hand-back and `AtOnce` redraw; a glide across the pulse's
     thresholds; a mute; a settings change at the next pattern. Fixtures are
     chosen by the branches they are shown to hit.
2. **Interpret built-in data.** `drawPattern` runs the six layers from Go
   values in the step shape, built from today's numbers, with the built-in
   knobs bound to their `Params` fields (not baked in as literals), and the
   golden passes unchanged. Nothing new is public yet.
3. **Knobs.** A mood may give knobs of its own curves, resolved in the
   derivation, and the settings path carries them (the two gaps above). The
   built-in knobs keep their fields and curves, and host settings still
   override them. The golden is unchanged, and `derive.golden` too.
4. **Expose it.** `MoodSpec` gains `:layers`, read by `score` (so lg, JS and EDN
   read it alike), validated and bounded like every spec, with
   `letgo/parity_test.go` updated. Before this lands, it says what a custom
   slot supports and how a host resets it. A mood without `:layers` plays the
   built-ins.
5. **Memory for any layer.** `:memory` with a named vary policy on any layer.
   The lead's and the pad's behaviour are unchanged, and the golden proves it.
   Memory stays out of the public schema until this slice defines it.
6. **The studio.** A layer's steps shown and edited, beside its palette slot.
7. **The glossary.** It gains *layer*, *slot* and *step*. *Track* updates to
   seven, bass included. The bed is split into the generator's sustained layers
   under a grid (the glossary's sense) and everything the mood plays (the
   studio's). *Layer* already names the architecture diagrams' tiers (game,
   sequencer, VM, buses, output), so the entry says which is meant.

Ahead of slice 4, arrangements can be written and registered by name, so they
can be tried by ear before `:layers` lands in moods. This is experimental, and
the format may change.

- `undertone/register-arrangement`, `engine.RegisterArrangement` and JS's
  `registerArrangement` take the step shape above for any of the drone, fifth,
  pad, air and pulse slots. A slot the arrangement leaves out plays the
  built-in layer.
- `ArrangementSpecByName` reads a built-in one back as a starting point.
- It can have knobs of its own (`:knobs`), each a curve over where the game
  stands: `{:base b :level l :tension t :lo lo :hi hi}`, terms 0 and clamp
  0..1 unless given. A layer names one wherever it names a built-in knob, as a
  level, a chance or a `:when`:

  ```clojure
  {:name :musicbox
   :knobs {:knob/box {:base 0.3 :tension 0.5}}
   :slot/air {:level :knob/box
              :steps [{:row 0 :pitch {:degree 0} :gate 2 :chance :knob/box}]}}
  ```

  Names in an arrangement are namespaced (2026-12-16), so a keyword says what
  it names: `:slot/air` the slot a layer plays in, `:knob/box` a knob,
  `:sound/drone` a slot's sound borrowed through `:sound` (formerly `:patch`).
  The bare forms (`:air`, `:box`, `:patch :drone`) read until 2026-12-17,
  while the projects using undertone moved over; since then they are refused
  with the namespaced spelling wanted. Palettes, moods, leads, themes and
  settings maps are namespaced the same way.

  This differs from slice 3's design in one way: the curve is read as the
  pattern is drawn, from the level and tension a derive hands on
  (`Params.Level`, `Params.Tension`, the `level` and `tension` settings),
  rather than resolved into a field a host can set. A host moves one only by
  moving level or tension. Slice 4 settles which way moods take, and a second
  axis (dread, say) would be one more term and one more field.
- The lead can't be replaced.
- The pad's strikes take only a row, a gate, a chance and a tone count, since
  voicing sets their patch and level.
- A pitch may be a scale degree counted from the chord's root, as the lead's
  line is (`{:degree 2}`), or one drawn from several (`{:degree [0 2 4]}`),
  moved by whole octaves (`:octave -1`): the plan's chord tones, as degrees.
- A registered name replaces its table from the next pattern drawn.

A mood entry can carry the same map as `:layers`, without a name: the mood
plays them with no arrangement picked. Also experimental.

- A derive registers them under `mood-layers-` and a name of their content, so a
  derive repeated every turn finds them registered and the synth keeps its
  table and motif memory. They are not listed among the arrangements to pick,
  and a host can't register a `mood-layers-` name.
- derive-spec hands them on as `:mood-arrangement`, beside `:mood-phrasing`
  and `:mood-memory`. A mood without layers sends `:none`, which clears the
  last mood's: the second gap slice 3 named.
- A host's `:arrangement` plays over the mood's layers, and `:none` gives
  them back. There is no setting yet that plays the built-in six over a
  mood's own layers.
- Knobs are read as the pattern is drawn (slice 3, above), in a mood's
  layers as in an arrangement's.
- A mood's lines that set a knob are written as that knob's curve
  (2026-12-17): `:knobs {:knob/pad-density {:base 0.55 :level 0.05}}`, in the
  same map as the knobs of its own that its layers read. These are resolved
  in the derivation, so a host's settings still override them, as slice 3
  planned; a mood's own knobs are still read as the pattern is drawn. A curve
  with no `:tension` term keeps the engine's tension rule for that knob, which
  is not linear for every knob (pad and lead density thin by a share), so the
  built-in moods derive exactly as before.
- The studio opens one from a link: `#mood=dungeon&layers=<the map>`.

## Open questions

Each has a leaning, from the review, to settle when its slice comes.

- **The lead's start and range.** It starts at a random scale index an octave
  up and walks inside a two-octave window, in the scale's own tones. Leaning:
  keep the walk as one built-in step kind with its start, move-before-play and
  clamp written down, until a second use wants a richer pitch source.
- **Vary on arbitrary steps.** Leaning: an explicit policy per layer, with
  repeat and redraw for any layer, the lead's and pad's kept, and a generic
  step edit added once it is defined.
- **Named signals.** Leaning: wait until two moods want one layer definition
  with different inputs, then use typed inputs with defaults, so a missing or
  renamed signal fails loudly instead of changing an arrangement.
- **Bass.** Grids write it and the generator does not, and a grid that asks for
  `Generated: LayerBass` gets silence today, so giving bass generated notes by
  default would change existing themes. Leaning: an explicit opt-in later,
  deciding grid ownership, `BassDB`, feel and the theme's bass patch then.
