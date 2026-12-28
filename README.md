<p align="center"><img src="docs/logo.png" width="160" alt="undertone logo: a pixel-art dungeon tunnel with a speaker sending a sound wave toward a doorway"></p>
<h1 align="center">undertone</h1>

A small generative-ambience engine for games, with a binding for
[let-go](https://github.com/nooga/let-go). It is a demo-sized homage to
[vsariola/sointu](https://github.com/vsariola/sointu): there is no sointu code
here, only its shape. Instruments are stacks of unit opcodes run by a tiny
per-sample VM, a tracker-style sequencer drives them, and the whole track is
derived from a seed.

**Try it in a browser: [matt.parrett.us/undertone](https://matt.parrett.us/undertone/)**
([Pages](#pages) lists every demo, diagram and doc).

[![The grid example: a step sequencer playing over the engine's bed, with lg mutations and a mood change](docs/grid.gif)](https://matt.parrett.us/undertone/grid-lg/)

The module has these parts:

| Package | What it is |
|---|---|
| `engine` | The synth VM, the sequencer, a one-shot sfx voice pool, and the game-state → parameters derivation. Plain Go; imports nothing from let-go. |
| `letgo` | The let-go binding: an `undertone` namespace that drives the engine from lg code, plus `undertone.ambience`, the derivation's lg names (it runs in Go). |
| `webaudio` | Browser output: an AudioWorklet fed in small slices from the page's event loop (see [In the browser](#in-the-browser)). |
| `cmd/undertone` | A CLI that plays live, renders WAVs and MIDI files, plays to a virtual MIDI source, and draws a four-band VU meter. |
| `cmd/slab2theme` | Exports a melody written in [Slab](https://github.com/nooga/slab) (its `.slab` project JSON) as a theme in the EDN `undertone/play-theme` takes, linting what a theme cannot hold. |
| [`examples/`](examples) | A step sequencer, the engine in a web page, and a let-go-driven game demo, each runnable in a browser. |

[VISION.md](VISION.md) says what undertone is for and what it won't be.

`cmd/lghost` is a minimal lg runner with the binding linked in, for trying the
namespace without lgx.

## Pages

Everything there is to look at or listen to, in one place.

| Page | What it is |
|---|---|
| [index](https://matt.parrett.us/undertone/) | The demos' landing page. |
| [grid](https://matt.parrett.us/undertone/grid/) | A step sequencer: lead, bass, pulse and drum lanes over the generated bed, in any mood. A link carries the pattern, or a chain of them. |
| [grid-lg](https://matt.parrett.us/undertone/grid-lg/) | The grid with a mutate button whose variations are lg code; the GIF above. |
| [player](https://matt.parrett.us/undertone/player/) | The engine alone, generative, with a four-band meter and query-string controls. |
| [designer](https://matt.parrett.us/undertone/designer/) | Shape a mood by ear and export it as EDN. |
| [descent](https://matt.parrett.us/undertone/descent/) | let-go driving the music and sound effects through a scripted descent and fight. |
| [layers, current](docs/architecture/current/diagram.png) | The pipeline from game to speaker, as it stood on 2026-10-17: knobs, sequencer, unit VM, buses, output. |
| [layers, decided](docs/architecture/decided/diagram.png) | The same layers with each issue placed where it lands, as decided on 2026-10-18. |
| [glossary](docs/architecture/GLOSSARY.md) | The vocabulary, from mood and tension to sample, block and control rate. |
| [docs/vm.md](docs/vm.md) | How the synth VM makes a sample, and its limits. |
| [docs/layers.md](docs/layers.md) | A proposal: the generator's layers as data a mood carries, with today's music kept byte for byte. |
| [examples/README.md](examples/README.md) | Building and running each demo locally. |
| [tesserae: the one-VM audio spike](https://github.com/mparrett/tesserae/blob/main/docs/audio/one-vm-spike.md) | How a let-go game plays undertone in the browser from its own worker, the design let-go's browser audio grew from. |
| [tesserae: the two-VM bridge](https://github.com/mparrett/tesserae/blob/main/docs/audio/two-vm-bridge.html) | The earlier design it replaced: a second wasm on the page. |

The demos rebuild from `main` on every push (`.github/workflows/pages.yml`).
The diagrams are drawn with agent-diagrams from the `diagram-state.json`
beside each. They predate authored themes and a change heard at once, and show
let-go's audio seam only as planned; it has since landed, natively
([#82](https://github.com/mparrett/undertone/pull/82)) and in the browser
([#86](https://github.com/mparrett/undertone/pull/86)).

## The engine

Music parameters come from game state:

- **mood**: `dungeon` (minor ladder, saw drone, fifth), `void` (past the
  dungeon: lower and slower, phrygian to locrian, a lowpassed drone and
  rumble in a large, dark room), `overworld`
  (mixolydian → major → lydian with elevation, sine bed, lifted bells),
  `meadow` (major, high and airy: near-silent drone, dense lifted bells),
  `aurora` (slow lydian veils through the delay, no drone, the odd chime),
  `stratosphere` (above aurora: thinner still, a high sine haze and wind in
  an open, bright room, with no lead),
  `village` (the first with drums: a swung kick, clap and shaker under
  kalimba and pluck, building to a festival with level), `rust`
  (industrial: detuned saws through swept resonant filters, a hiss bed, a
  tritone, sinking as level rises; under tension a broken beat with ratchets
  comes in on an industrial kit) or `forge` (rust's rhythmic sibling: the
  same kit and broken beat playing from the start, faster and opening with
  level, driven harder by tension).
  Moods are rows in a table (`engine/mood.go`), so adding one is an entry
  there
- **level**: depth darkens, slows and thickens; elevation brightens; a mood's `open`
  line can also open or close its resonant filters with level
- **tension** (0..1): raises tempo, fades in a low pulse, slides the second
  drone from fifth to tritone to minor ninth, thins the calm layers, in a
  mood with drums fills in the shaker and hits harder, and sets grit, which
  overdrives and degrades the patches built for it (`rust`'s); a game can
  also set `:grit` on its own
- **seed**: picks from hand-tuned option tables, including the lead
  instrument (bell, chime, clang, kalimba, reed, or a Karplus-Strong pluck)

`Synth.SetParameters` stages a new parameter set and applies it at the next
pattern boundary, so a change mid-playback is a seamless transition. Output is
44.1 kHz 16-bit stereo through a cross-fed delay bus and a tanh soft clip.
Out-of-range parameters are clamped rather than trusted, since they often come
from lg code or a page.

The sequencer is a 16-row tracker underneath. `Synth.SetGrid` hands it a
written pattern (lead and bass lanes of scale degrees, a pulse lane, and
kick, clap and shaker lanes of sixteenths in groove notation) to play in place
of the generated one, optionally over the generated drone, pad and air;
`SeedGrid` derives a starting pattern from a seed, writing out the mood's
groove if it has one. The
[grid example](examples/grid) is a step sequencer built on it.

An authored theme is grids played in order, one per pattern: a title theme,
a boss phrase, an outro. `Synth.PlayTheme` starts one at once from its first
grid, and its `Then` says what follows the last: `ThenGenerate` hands back
to the generator, `ThenSilence` rests until the next theme, and `ThenLoop`
repeats it. `ThemePlaying` reports whether it has still to finish. A theme is
written in scale degrees, so it plays in the key and tempo the params set.

`Synth.ReviseTheme` replaces what the playing theme holds and keeps its
place, where `PlayTheme` would start over: it is to a theme what `SetGrid`
is to one grid. It takes the whole theme and when to land it. `AtNextRow` is
for an editor, a change being heard the next time the playhead passes it.
`AtNextGrid` and `AtNextLoop` wait for that boundary, so a host can make the
next pass's variation ready during this one and never has to meet the
boundary itself; `Position` says which grid and which pass is playing.

`Synth.Rewind` starts what is playing over from the top: a grid or the
generator from the first row of a new pattern, a theme from its first grid.

One-shots run beside the sequencer in an 8-voice pool that the sequencer never
sees, so a trigger cannot change the music's random streams. Patches:
`footstep`, `hit`, `thud`, `creak`, `cry`, `sink`, `lift`, `thunk`, `snap`,
`twang`, `pluck`, and for arcade games `blip`, `tink`, `zap`, `fall`. Triggers
take a gain, a pan, a sample-accurate delay, and either a MIDI note or a scale
degree resolved against the current parameters, so a pickup chime lands in the
music's key. A repeat of the same shot at the same note within 30 ms is
dropped, so a cascade of hits in one frame plays once; when the pool is full, a
new shot takes the quietest voice.

A game adds its own shots at runtime with `engine.RegisterShot` or
`undertone/register-shot`. A `ShotSpec` is a patch and a gate as data, and
`ShotByName` gives any built-in in that form to start from. A patch the synth
could not run safely, one that would overrun the VM's stack or let an envelope
diverge, is refused with the reason.

### Your own moods

A game can bring moods of its own without a fork. A mood is data: lines in
level, scales, leads and grooves, naming one of the built-in palettes for its
patches. Start from a built-in, change what differs, and derive parameters
from it as from any mood:

```go
crypt, _ := engine.MoodByName("dungeon")
crypt.Name = "crypt"
crypt.BPM.Base -= 10
crypt.Leads = []string{"clang", "clang"}
p, err := crypt.Derive(seed, level, tension)
if err != nil { // an unknown palette, lead or groove
	return err
}
synth.SetParameters(p)
```

From lg, a mood is a map in the shape of `ambience/moods`, with a `:palette`:

```clojure
(def crypt (-> (get ambience/moods :dungeon)
               (assoc :palette :palette/dungeon :leads [:lead/clang :lead/clang])
               (update-in [:bpm :base] - 10.0)))
(ambience/score-spec! crypt seed level tension)
```

A mood's lines that set a knob are written as that knob's curve, the way an
arrangement writes its own: `:knobs {:knob/drone-gain {:base 0.55 :level 0.06 :hi 0.9}}`,
for `drone-gain`, `fifth-gain`, `pad-density`, `lead-density`, `air-gain` and,
optionally, `pulse-gain`. A curve without a `:tension` term keeps the engine's own
tension rule for that knob (the fifth rises, the pad and lead thin, the air
rises, the pulse follows tension, the drone holds), which is how every built-in
mood plays. One with `:tension t` is `base + level × l + t × tension`, clamped
to its `:lo`..`:hi` (0..1 unless written, as an arrangement's knob is), in place
of the rule. A `pulse-gain` curve moves the pulse alone: phrasing and the
drums' fills follow the game's tension, the `:tension` setting. A knob of the mood's own, which its `:layers` read, sits in
the same map. `:bpm`, `:drums`, `:busy` and `:open` are lines of the mood's own,
`{:base b :level l}`. Phrasing's `:drop` names slots, `[:slot/pad :slot/lead]`.
A mood starts with every layer in: its arc opens at the hold, then thins, may
break, and returns. `:build true` in `:phrasing` opens the arc with a build
instead, the dropped layers coming in one by one; no built-in mood asks for
it. Setting it while the music plays starts the arc again, into the build.
This shape dates from 2026-12-17; the old `:drone {:base … :step …}` is refused
with the knob it moved to.

The [designer](examples/designer) shapes one by ear and exports it as that
map (`MoodSpec.EDN`). `engine.PaletteNames`, `LeadNames` and `GrooveNames` list
what a mood can name, built-in and registered.

### Your own patches, palettes and leads

A mood's patches can be a game's own too. `engine.RegisterPalette` (or
`undertone/register-palette`) makes a `PaletteSpec`, the patch each track plays
and the drum kit's lanes, a palette a mood names like a built-in one, and
`engine.RegisterLead` (`undertone/register-lead`) does the same for a lead.
`PaletteSpecByName` and `LeadSpecByName` give any built-in in that form to
start from:

```clojure
(undertone/register-palette
  {:name :ember
   :sound/drone {:name :ember-drone :patch [[:env 4.0 2.0 1.0 8.0] [:osc 0.0 :saw 0.0 1.0]
                                            [:mul] [:lpf 220.0] [:out 0.4 0.5]]}
   :sound/fifth :patch/smear :sound/pad :patch/smear :sound/air :patch/hiss :sound/pulse :patch/grind
   :kit [{:note 33 :patch :patch/slam} :default :default]})
(undertone/register-lead {:name :glass :gate 1 :patch [[:env 0.001 1.2 0 0.6] [:osc 0 :sine 0 1]
                                                         [:mul] [:send 0.5] [:out 0.5 0.5]]})
(undertone/set-parameters {:palette :palette/ember :lead :lead/glass})
```

A palette's keys say which slot's sound they set (`:sound/drone`), and a
patch named by reference is `:patch/smear`; a palette or lead's own `:name`
stays a bare keyword. A bare form (`:drone :smear`) is refused, since 2026-12-17. A key a palette doesn't know
is refused, since 2026-12-16, rather than dropped: a misspelt slot used to play the
base's sound with no error. Move a note or comment out of the map.

To change only some tracks, start from another palette with `:base`: every
track the map leaves out, and the kit if it gives none, is the base's, read
as it is when the palette registers. A palette may also take a built-in's
name, and then plays wherever that name is heard, in every mood built on it
(meadow and village play overworld's) and at `:palette`; a `:base` of its
own name is the built-in. So one call gives the dungeon mood a softer bass:

```clojure
(undertone/register-palette
  {:name :dungeon :base :palette/dungeon
   :sound/bass [[:env 0.01 0.4 0.6 0.3] [:osc 0 :sine 0 1] [:mul] [:out 0.1 0.5]]})
```

A sound used in more than one place can be registered once as a patch with
`engine.RegisterPatch` (`undertone/register-patch`), and named by keyword
from a palette's tracks and kit lanes and from a lead's `:patch`. Patches are
the sounds; palettes and leads arrange them. Registering a patch again
retunes every registered palette and lead that names it, heard from the next
`set-parameters`. A patch can't take a built-in patch's name (`PatchNames`
lists them).

```clojure
(undertone/register-patch {:name :felt :patch [[:env 0.002 0.9 0 0.4] [:osc 0 :saw 0 1]
                                               [:mul] [:lpf 1800] [:out 0.4 0.5]]})
(undertone/register-palette {:name :ember :base :palette/dungeon :sound/pad :patch/felt})
(undertone/register-lead {:name :felt-lead :gate 1 :patch :patch/felt})
```

A track names a patch by keyword or gives its units. A palette's
patches are checked as a shot's are, but may release over up to 10 s and
out at up to 4, as the built-in beds do. A palette has no patch for the lead
track: what plays there is a lead, so a game's own melody sound is a
registered lead. A registered lead plays at the level its patch sets, without
the measured trim a built-in lead has.
`:bass` is optional: it is what a theme's bass lane plays, and left out, it
is the string bass (`:pluck`) every theme has. Generated music never plays
it. It plays at the lane's fixed gain, 3.4 times its `:out`, which is set
for the quiet pluck, so a bass of your own needs a low `:out` (around 0.1
for a sine) to sit where the string does. To play a lead instrument there
instead, name it with `:bass` on the theme or in `set-parameters` (below);
the built-in leads are level-matched for you, and a registered lead plays
at the same 3.4 times its `:out` as a palette bass.
`PaletteSpec.EDN` and `LeadSpec.EDN` write the maps these take.

### Determinism

The same parameters render byte-identical audio **on one CPU architecture**.
The derivation itself is pinned across architectures (its products go through
explicit `float64` conversions, so Go cannot fuse them into FMA on arm64). The
per-sample VM and the pattern builder still contain unfused products, so a
render on arm64 and one on amd64 can differ in the last bit. Compare renders on
the same architecture.

## The CLI

```
go install github.com/mparrett/undertone/cmd/undertone@latest

undertone -play                            # live, endless
undertone -play -depth 5 -tension 0.8      # deeper and more dangerous
undertone -play -mood overworld -depth 3   # -depth -3 is the same thing
undertone -play -vu compact                # meters: bars | compact | tall
undertone -wav out.wav -depth 4 -lead pluck -dur 30
undertone -midi-file out.mid -mood forge -dur 60     # add -wav out.wav for both, aligned
undertone -midi-live -mood village                   # macOS: a MIDI source named "undertone"
undertone -midi-live -midi-split -layer lead,drums   # a source per layer: "undertone lead", "undertone drums"
undertone -midi-file title.mid -theme title.edn      # an authored theme; also with -wav, -play, -midi-live
```

`-theme` plays an authored theme from an EDN file, in the mood, seed and lead
the other flags set. The file is the map `undertone/play-theme` takes, or a
`(def ...)` of one, as copied from a game's source: `{:grids [{:lead [1 0 3 0 5
0 0 0 8] :bass [1 0 0 0 5] :pulse [true false false false true] :drums
["x...x..."] :bed false}] :then :silence}`. A lane is a vector, a scale degree
a step for the lead and bass (0 rests), true for a pulse step that sounds, and
one shorter than the grid rests for the rest of it. Through v0.3.0 the file was
JSON; `examples/theme_json_to_edn.py` rewrites one. Every key
is optional. Without `-dur`, a render lasts the theme and four seconds more
for it to ring out; a looping theme renders `-dur`'s default. `-seed` takes a
negative number as a signed 64-bit seed, as a game passes one. `-feel 0.6` plays
the theme with that much feel (see `:feel` below).

The MIDI output is the notes the sequencer starts, for a DAW to play through
its own instruments: one channel per layer (drone 1, fifth 2, pad 3, lead 4,
air 5, pulse 6, a theme's bass 8) and the drums on 10 as General MIDI kick 36, clap 39 and
shaker 82. Velocity is the note's gain × 127. A track note lasts its gate
(drone and fifth 16 rows, pad 6, air 10, pulse 1, the lead its instrument's
gate), or until the track's next note cuts it, as its single voice does; a
drum strike lasts a 16th. The file's tempo is the synth's row length, so
notes sit on the grid and line up with a WAV of the same render.
`-midi-live` renders in real time without audio and needs a cgo build on
macOS. It publishes one virtual source, `undertone`, with the layers on the
channels above. `-midi-split` publishes a source per layer instead, named
`undertone <layer>` (`undertone drone`, `undertone lead`, `undertone drums`,
...), each carrying only its layer, on the same channel it has in the single
source. A DAW such as Slab can then give each track a source by name rather
than a channel, and a receiver that reads only channels hears what it did
before. `-layer` limits either mode to the layers named; with `-midi-split`
only their sources are created. On ctrl-C every source gets note-offs for
what is still sounding and all-notes-off (CC 123).

## The let-go binding

Importing `github.com/mparrett/undertone/letgo` registers the `undertone`
namespace from the package's `init`, so lg code can call it with no generated
interop. It was `audio` until 2026-10-20; that name is left for let-go's own
audio seam ([nooga/let-go#255](https://github.com/nooga/let-go/issues/255)).

Each engine export has an lg counterpart, a native or a `set-parameters` key,
or is Go-only on purpose, with the reason. `letgo/parity_test.go` keeps that
decision: a new export, or a `Params` field without a key, fails it until
someone records which. The same test holds the JavaScript binding to lg's by
name: each `undertone/` native has a `jsbind` verb, or is left to a page's own
Go with the reason, so neither binding gains a verb the other never hears of.

| native | |
|---|---|
| `undertone/set-parameters` | one map, merged over the current state, applied at the next pattern boundary; unknown keys are ignored. `(undertone/set-parameters m :now)` is the same merge heard within one block of 128 frames instead, with short fades so it does not click: for a scene switch, or tension rising. `(undertone/set-parameters m {:over 8.0})` is a glide: it starts now and takes that many seconds (up to 60) to arrive, the levels moving every row, the densities and the tempo at each pattern, and what cannot be part-way (the key, the lead, the groove) changing once, at the next pattern; the glide ends at the first pattern at or past its seconds, and a newer change replaces it from wherever it had got to. It answers where the change will land, `{:pattern 12 :row 0 :at :pattern :bounded? false}` in `position`'s count, or nil while stopped or still starting (a browser waiting for its first gesture), when it lands as the music starts |
| `undertone/music-start`, `undertone/music-stop` | playback |
| `undertone/set-music-gain` | the music's level under the one-shots, 0..1; glides there over 50 ms |
| `undertone/glide-music-gain` | the same over a chosen number of seconds, to duck the music under a big one-shot and bring it back; before playback starts it runs from the last set level, so `(set-music-gain 0)` then a glide up fades the music in |
| `undertone/set-sfx-gain` | every one-shot's level over the music, 0..1: the effects volume; glides there over 50 ms |
| `undertone/set-default-pan-law` | how a shot's `:pan` splits it between the channels when its trigger names no `:pan-law`: `:linear` (the default, the law `:out` uses: a shot at either edge is 3 dB louder than at centre) or `:equal-power` (the same loudness at every pan; centre unchanged) |
| `undertone/glide-sfx-gain` | the same over a chosen number of seconds |
| `undertone/set-queue` | browser only, and not in a `-w-audio` bundle (the seam owns the queue there): milliseconds of audio queued ahead of the speaker, for tuning per device without a rebuild; clamped to the ring, with the clamp reported on stderr |
| `undertone/play-theme` | `{:grids [{:lead [1 0 3] :bass [1] :pulse [true] :drums ["X..." "" "x.x."] :bed false} ...] :then :generate}`: an authored theme, from its first grid at once; `:then` is `:generate`, `:silence` or `:loop`; `:bass :reed` plays that lead instrument on the bass lane for as long as the theme does, through mood changes; a grid's `:octave 1` or `:octave -1` moves the lead it writes an octave up or down. A grid also takes three vectors of layer names: `:generated`, the layers the generator plays for that grid (`:bed true` is shorthand for `[:drone :fifth :pad :air]` and adds to it; a lane the grid writes rests while its layer is named), `:arc`, the lanes the arc's sections may level, and `:varies`, the lanes memory may vary (the lead is the one it keeps lines for), as in `{:lead [1 0 3] :bed true :generated [:drums] :arc [:lead] :varies [:lead]}`; nil stops it. Sent before `music-start`, it starts with the music |
| `undertone/revise-theme` | `(undertone/revise-theme theme :row)`: replaces what the playing theme holds, `theme` as `play-theme` takes it and always whole, and keeps its place: nothing is cut and nothing starts over. `:row` lands on the next row, `:grid` as the next grid starts, `:loop` as a `:loop` theme next starts over. One `:grid` or `:loop` revision waits at a time, a later one replacing it; a `:row` one meanwhile leaves it waiting. Ignored when no theme is playing |
| `undertone/end-theme` | `{:grids 1}`, `{:bars 1}` or `{:rows 4}`: ends the playing theme after that many units, counted from the one playing now (at a boundary, the one starting), then as its `:then` says, a `:loop` handing back to the generator. A grid is 16 rows, a bar 8, a row an eighth note. For a title theme that loops until the player starts and then finishes its phrase |
| `undertone/theme-playing?` | whether the last theme has still to finish |
| `undertone/position` | where the sequencer is, for a playhead: `{:row 3 :pattern 12 :frame 1234567 :pending? false :theme-pending? false :heard? true :theme-grid 2 :theme-pass 0}`, or nil while stopped. `:theme-grid` is which grid of a theme the row is in, from 0, and `:theme-pass` how many times the theme had played through before; both nil outside a theme. `:heard?` is true when the row is the one at the speaker (the output reports its queue: the browser's webaudio), false when it is the last row rendered, ahead by the output's latency. `:pending?` is a `set-parameters` waiting for the next pattern, `:theme-pending?` a `play-theme` about to start |
| `undertone/layer-levels` | how loud each layer is now: `{:drone 0.12 :fifth 0.05 :pad 0 :lead 0.2 :air 0.01 :pulse 0 :drums 0.3 :bass 0.15}`, or nil while stopped; `:bass` is a theme's grid bass, 0 in generated music. A peak envelope of each layer's dry output, letting go over about 400 ms: before the music gain and the delay and reverb, and whether or not the layer is muted, so a muted layer still shows it plays. Silent while the music is paused |
| `undertone/levels` | the mix's meter in four bands, `{:sub :low-mid :mid :high}`, the same envelope the CLI's `-vu` draws; nil while stopped |
| `undertone/note-events` | the notes the music started since a cursor, for a piano roll: `(undertone/note-events cursor)`, starting from 0 or nil (a cursor kept across `music-stop` and `music-start` reads the new music from its start), returns `{:next 812 :dropped 0 :now 1234567 :heard? true :events [{:layer :lead :kind :note :note 72 :gain 0.55 :row 3 :pattern 12 :frame 1230000} ...]}`; pass `:next` back next time. Drum events add `:lane` (`:kick`, `:clap` or `:shaker`, named for the default kit: a palette may put other sounds in them) and have kinds `:on`, `:off`, `:ratchet` and `:grace`; a track's are `:note`, `:retrigger` (heard 5 ms late, after the last note fades) and `:revoice` (a `set-parameters` with `:now` moving a held note). `:now` is the frame at the speaker when `:heard?`, else the last one rendered, on the events' clock. The music keeps the last 256; a reader further behind gets the newest and `:dropped` counts the rest. Muted layers report their notes; one-shots never appear. Nil while stopped |
| `undertone/audio-stats` | how the render and the output are keeping up: `{:reads 812 :render-ms-last 0.4 :render-ms-mean 0.3 :render-ms-max 2.1 :over 0 :underruns 0 :queued-ms 58}`, or nil while stopped. `:over` counts renders that took longer than the audio they made. `:underruns` (the 128-frame quanta, 2.9 ms each, the speaker had to fill with silence: one 12 ms stall counts about 4) and `:queued-ms` come only from the browser's webaudio output, and are absent elsewhere. In a browser the render times are as coarse as `performance.now`, up to 1 ms on a page that isn't cross-origin isolated |
| `undertone/trigger` | a trigger map (`{:shot :shot/hit :gain 0.8 :pan 0.3}`) or a vector of them; fire-and-forget. `:send` and `:verb` (0..1, 1 as authored) scale that trigger's send to the shared delay and room, so `:send 0` keeps a sound out of the music's echo. `:group` (a keyword or string) tags it for `undertone/cut`. `:pan-law` (`:linear` or `:equal-power`) overrides `undertone/set-default-pan-law` for that trigger |
| `undertone/cut` | `{:group :run :fade-ms 30}`: stops that group's shots, dropping those still waiting on their `:delay-ms` and fading out those sounding (`:fade-ms` 30 by default, held to 5..2000); shots triggered after it play. For a phrase that has to end when something else does, such as a run under a loading screen |
| `undertone/register-shot` | a game's own one-shot (`{:name :ping :gate-ms 20 :patch [[:env 0.001 0.2 0 0.1] [:osc 0 :sine 0 1] [:mul] [:out 0.5 0.5]]}`); a patch the synth could not run safely is an error |
| `undertone/register-patch` | a game's own patch, for its palettes' tracks and lanes and its leads to name by keyword (`PatchSpec.EDN`); registering it again retunes them; a built-in patch's name is refused |
| `undertone/register-palette`, `undertone/register-lead` | a game's own palette or lead, for a mood's `:palette`, `:leads` or a `:lead` (`PaletteSpec.EDN`, `LeadSpec.EDN`); a palette's `:base :aurora` fills the tracks it leaves out, and a built-in's name replaces that built-in; an error as for a shot |
| `undertone/render-wav` | `(undertone/render-wav "out.wav" 20.0)`: offline render of the current parameters and music gain (set it to 0 to render shots dry), for checking determinism without a sound card. It returns the PCM's SHA-256 as hex, and a nil path skips the file. An optional script plays calls at given seconds, so a test can pin a theme or an outro by hash: `[[0.0 :play-theme {...}] [4.5 :trigger {:shot :hit}] [8.0 :set-parameters [{:mood :rust} :now]]]`, with `:set-parameters` (a map, or `[map when]`, the when as the native takes it, `{:over 8.0}` too), `:play-theme`, `:trigger` and `:cut` taking what the natives take. A script is stricter than live calls: a trigger it cannot play is an error, not dropped. `:until-silent` in place of the seconds renders until the sound has ended, so a short shot is not padded with silence and a long tail is not cut: the shots are done, the script has nothing left to play, and the output has stayed under −60 dBFS for an echo's period. The file ends 10 ms after the last audible frame, at most 60 s in; a bed playing above that level runs the full 60 s. Renders run up to 600 s |
| `undertone/derive-spec`, `undertone/moods-edn` | the mood derivation behind `undertone.ambience`: a mood entry, seed, level and tension to a parameter map, and the built-in mood table as EDN. Pure functions; call them through `ambience/derive-spec`, `ambience/derive-mood` and `ambience/moods` |

The surface is write-only for a game: nothing it needs reads audio state back
into lg, so game logic need not branch on whether a sound played and replays
stay deterministic. `undertone/position`, the two level natives,
`undertone/note-events` and `undertone/audio-stats` are the exceptions, for tools that draw or diagnose the music: they read the audio
thread's state, so a game that branches on them gives up deterministic
replays.
Triggers sent before the music starts are dropped silently.
A theme sent before the music starts waits for it, but it is checked at
once, so a game's tests can check its themes with no audio. A lead or bass
degree outside 0..8, a lead, bass or pulse lane longer than 16 steps, or more
than three drum lanes is an error from `play-theme`. Drum strings are not
checked: they run to 32 sixteenths, and a character other than `X`, `x` or
`o` plays as a rest.

The natives act on a default `letgo.Music`. A Go host that wants to own the
instance creates one with `letgo.NewMusic` and calls `letgo.SetMusic` before
running lg code. Importing the package also registers `undertone.ambience`,
the lg derivation, so `(require '[undertone.ambience :as ambience])` resolves in
any binary that links it, with no source path: a custom `lg`, a `cli.Main`
host, a browser build. A Go host can call `letgo.LoadEmbedded`, which requires
it as `ambience` in the host's namespace.

### With lgx

Link the binding into a built `lg` runtime as a Go dep. It registers itself,
so it needs `:go/version` and no `:go/interop`:

```clojure
{:lg-runtime :built
 :lg-version "1.13.0"
 :deps {github.com/mparrett/undertone/letgo {:go/version "main"}}}
```

`:go/version` takes anything Go accepts: a tag, a commit, a branch. Then, from
lg:

```clojure
(undertone/set-parameters {:mood :mood/dungeon :bpm 54.0 :root 38 :drone-gain 0.5})
(undertone/music-start)
(undertone/trigger {:shot :shot/footstep :gain 0.3 :pan 0.4})
```

A map sets only the keys it names; the rest keep their values. To balance
the mix, `:lead-db`, `:pad-db` and `:bass-db` (a theme's grid bass) trim
those layers in dB, 0 being as authored, and `:mute` silences layers by
name (`[:slot/lead :slot/drums]`; `[]` unmutes). With `:now`, notes
already sounding fade to the new level.

A map's keys are bare, since each is a setting; a value that names something
says what it names: `:mood/dungeon`, `:palette/ember`, `:lead/reed` (for
`:lead` and `:bass`), `:groove/amble`, `:arrangement/flooded-ruins`, and
`:slot/` in `:mute`. `:none` stays bare. A bare name is refused, since 2026-12-17,
with the namespaced spelling it wants.

`:bass` names the lead instrument (`:lead/reed`, `:lead/bell`, any lead) a theme's bass
lane plays. A built-in lead plays at a gain measured to match the string
bass; a registered one at 3.4 times its `:out`, as a palette bass does. It belongs to the
palette, so the next `:mood` or `:palette` brings that palette's bass back;
a `:bass` in the same map as either wins. For a bass that holds across mood
changes, put `:bass` on the theme instead (`play-theme`), where it lasts as
long as the theme. An unknown name is an error.

A mood entry can carry its own `:lead-db` and `:pad-db`, its balance as
authored. They add to the game's: derive-spec hands them over as
`:mood-lead-db` and `:mood-pad-db`, so a game's `:lead-db` holds across
mood changes and each mood keeps its own correction.

derive-spec also hands over the `:level` and `:tension` it derived from.
The mood's levels and chances have already read them, so sending one alone
moves nothing of the mood's: only an arrangement's own knobs follow them
(experimental, `docs/layers.md`).

```clojure
(undertone/set-parameters {:lead-db -3 :bass-db 2} :now)
```

`:feel`, 0 to 1, plays the lead and the bass less evenly, whether a theme or
grid wrote the note or the generator drew it. At 0, the default, every note is
struck alike. Raised, a note's level
follows its place in the bar (at 1 a downbeat is about 3 dB up and an offbeat
2 dB down), a harder note is brighter and rings longer, and each note differs
a little from the last in level, tone and tuning (6 cents at most). It is
seeded, so a render repeats, and it holds across mood changes as the trims do.
The rest of the generated bed (drone, fifth, pad, air, pulse, drums) is not
touched.

Timing loosens with it. A note with feel starts a little after its row, never
before: at 1, between 0 and 25 ms after. The amount wanders from note to note
as a player's does, offbeats lean about 5 ms later than beats, and the bass
sits about 4 ms behind the lead. The rows themselves do not move, so a
playhead reading `undertone/position` is unaffected. The lead and bass do end
up behind the bed and the drums on average, by under 15 ms at 1.

```clojure
(undertone/set-parameters {:feel 0.6})
```

What "brighter" means depends on the voice. One built from partials (chime,
kalimba) gets quieter, shorter upper partials on a soft note; one with a
lowpass (pluck, reed) a lower cutoff. Bell and clang have neither, and take
only the level, the ring and the tuning.

The `undertone.ambience` namespace that derives full parameter maps from
`(seed, depth, tension)` comes with the import, as above; its source is
`letgo/lg/ambience.lg`.

`undertone.tension` comes with it too, and is the short way in: a driver that
turns what a game knows into parameter changes, so a game sends no parameter
maps of its own.

```clojure
(require '[undertone.tension :as tension])
(tension/place! {:mood :dungeon :seed 7 :level 2})   ; where the player is
(tension/step! 0.8)                                  ; each turn: how tense, 0 to 1
```

Each step, tension rises to the target at once and otherwise falls by a
tenth, is rounded to 1/32, and is sent only if that moved: a rise or a new
place is heard now, a fall at the next pattern. The game steps it, so its
clock is the game's turns, and the same calls give the same music.
`(tension/restart! {:decay 0.8 :steps 16})` starts a run over with other
measures (`:fall-over 4.0` has a fall ease in over four seconds from now,
where it otherwise waits for the pattern and lands whole), and `(tension/resend!)` sends the place again after something else
changed the music, which the driver cannot see. The whole driver is one pure function, `tension/advance`, from a
state and an input to a new state and what to send; a game with other
things to say about itself can write its own in that shape, over
`undertone/set-parameters`. Its source is `letgo/lg/tension.lg`.

### Without lgx

```
go run ./cmd/lghost -e '(do (ambience/score! 7 4 0.6) (undertone/music-start) (sleep 60000))'
go run ./cmd/lghost -e '(do (ambience/score! 7 4 0.6) (undertone/render-wav "out.wav" 20.0))'
```

The derivation runs in Go; `ambience/derive-mood` and `ambience/derive-spec`
call it through `undertone/derive-spec`, and `ambience/moods` is the built-in
table as data. `ambience.lg` also keeps a seeded rng for sound-effect code,
and two things about it are worth knowing if you write similar code in lg.
First, lg's `*` raises on overflow, so seed mixing needs `unchecked-multiply`.
Second, lg has no unsigned integer, so an unsigned remainder needs doing by
hand (`ambience/umod`).

### A full lg CLI with audio

A program that already runs on the stock `lg` CLI, with its flags (`-source-paths`,
`-storage-id`, …), can keep them all by building that CLI with the binding linked
in. The whole `main.go` is:

```go
package main

import (
	"os"

	"github.com/nooga/let-go/pkg/cli"

	"github.com/mparrett/undertone/letgo"
)

func main() {
	_ = letgo.CurrentMusic() // the import registers the undertone namespace
	os.Exit(cli.Main("dev", "undertone"))
}
```

Run the program with this binary in place of `lg`. The import also registers
`undertone.ambience`, so a program that uses it requires
`[undertone.ambience :as ambience]` with no source path. To keep one codebase that also runs on a
stock `lg`, where there is no `undertone` namespace, look the natives up at runtime:
`(resolve 'undertone/trigger)` is nil there.

## Native playback

An lg host built with `-tags audio_oto` has let-go's audio seam
([nooga/let-go#255](https://github.com/nooga/let-go/issues/255)), and
`letgo.Music` plays as one stream in its mix, beside the guest's own
`audio/tone` and `audio/sample` sounds (`letgo/output_native_seam.go`). oto
allows one context per process, so the music can't open a player of its own
there. Its latency is then the seam's: `audio.Default().Configure` from Go, or
`LETGO_AUDIO_QUEUE` and `LETGO_AUDIO_DEVICE_FRAMES`; the `nativeaudio` options
and `UNDERTONE_*` variables below don't apply.

Without the tag, and for a Go game with no let-go, `letgo.Music` and
`cmd/undertone` play through the `nativeaudio` package, which wraps
[oto](https://github.com/ebitengine/oto) and has the same `Open`, `Pause`,
`Resume` and `Close` as `webaudio`. A Go game can call
`nativeaudio.Open(synth, nativeaudio.Options{SampleRate: engine.SampleRate})`
itself. The package keeps oto's rules in one place:

- **One context per process.** It is opened once and shared, so a player
  closed and opened again reuses it.
- **Keep the player reachable.** oto attaches a cleanup to every `*oto.Player`
  that closes it once the handle is unreachable, and its internal mixer does
  not keep the handle alive
  ([ebitengine/oto#293](https://github.com/ebitengine/oto/issues/293)). A
  player held only in a local stops at the next GC, silently, with no error.
  `nativeaudio.Player` keeps it in a field, and
  `cmd/undertone/playerlifetime_test.go` parses every `NewPlayer` call site in
  the module and fails on one that is neither stored in a field nor kept
  alive.
- **Short buffers.** It opens oto with a 1024-frame device buffer and a
  40 ms read-ahead, in place of oto's streaming-oriented defaults
  (`nativeaudio/latency.go`). Measured 2026-10-26 on a MacBook Air, speaker
  to mic, trigger-to-sound is a median of 150–158 ms at 40 ms and 119–128 ms
  at 24 ms. 24 ms played clean in tesserae but crackled in xsofy, so it is
  for a host to ask for, not the default: a Go host through
  `Options.Queue`, an untagged lg host through `UNDERTONE_PLAYER_BUFFER=24ms`,
  and a tagged one through `LETGO_AUDIO_QUEUE=24ms`. 512 frames
  measured faster but crackled under real play. (The older 820 → 130 ms figures came from
  headless Chromium through oto's web backend, 2026-08-24.) `Options.Queue`
  sets the read-ahead: the CLI asks for 500 ms, since a bed alone has no
  one-shots waiting behind it and the slack survives a slow terminal. For
  latency experiments without a rebuild, `UNDERTONE_PLAYER_BUFFER` (a
  duration such as `20ms`) and `UNDERTONE_DEVICE_FRAMES` (a power of two
  from 64 to 16384) override both buffers; a bad value, or a read-ahead
  set shorter than the device buffer, is an error from `Open`, while the
  default read-ahead stretches to one device buffer.

## One reader

What a host sends is read in one place, package `score`, whichever host it is.
It takes plain Go values (a map, a slice, a number, a string, a boolean), and
each kind of host has a small door that turns what it holds into those: the lg
binding its values, `jsbind` a JavaScript object, and `score.Read` EDN text. A
name may be written `:reed` or `"reed"`, so a JSON object decoded into the same
values reads the same. So the map `undertone/play-theme` takes is also what a
theme file holds, what a page's text box holds, and the object a page passes.
`score.Pretty` writes it back out.

A grid and a theme are each described once, in a table of keys that the reader
and the writer both walk, and a key that is not in it is an error from every
host. As of 2026-12-05 everything lg sends goes through it: a theme, the
settings (the map `undertone/set-parameters` takes, and when it lands), a
mood's entry, a shot's, a lead's and a palette's spec, a trigger and a cut.
Two pages still keep a shape of their own. The grid page's settings: half of
them are its arc dials, which the map has no keys for. And the Designer's
mood, which it edits as JSON.

`jsbind` is the engine's binding for JavaScript, as `letgo` is lg's: the same
verbs in camel case, taking the same shapes, or the EDN text as a string. So
far the settings', `setParameters(map, when)` and `deriveSpec(mood, seed, level,
tension)`; a sound's, `registerShot(spec)`, `registerLead(spec)`,
`registerPalette(spec)`, `trigger(shots)` and `cut(map)`; and a theme's: `playTheme(theme)`, `reviseTheme(theme, when)`,
`endTheme(count)`, `themePlaying()`, and beside them `readTheme`, `themeEDN`
and `readEDN`. A theme's verbs answer `""`, or why not; one that has something
to hand back answers `{value}` or `{error}`. A seed past 2^53 goes each way as
a decimal string, since a JavaScript number cannot hold one.
`jsbind.Add(api, synth)` adds them to a page's object of functions; the studio
and the grid page use them.

## In the browser

`letgo.Music` and `cmd/undertone` play through the `webaudio` package under
`GOOS=js`, not oto. oto's browser backend renders a whole buffer inside the
audio thread's refill deadline, and Go's wasm has one thread with no
preemption, so on a phone the burst overran the deadline and crackled at every
buffer size tried. `webaudio` decouples the two: an AudioWorklet only copies
out of a ring, and a goroutine renders 512-frame slices within a 3 ms budget
until about 300 ms is queued, then yields to the page. The queue doubles as
latency, since a one-shot is rendered behind whatever is already queued:
`Options.Queue` sets it and `Player.SetQueue` changes it while playing.
`letgo` asks for 60 ms on a cross-origin isolated page, because at 300 a
game's sounds landed 100–300 ms after what caused them. Over minutes of play
in tesserae on an iPhone 13 Pro (2026-10-26), 60, 80, 120 and 200 ms counted
no underruns, and 40 ms counted 8. Elsewhere it asks for 80 ms, since the
message path below was not measured at 60. The cost is stall tolerance: a
main-thread stall longer than the queue empties the ring, so letgo games
trade the 300 ms default's margin for prompt sound. Where the page is
cross-origin isolated the ring is a SharedArrayBuffer; elsewhere slices
travel as transferred messages. Both played without a dropout on an iPhone at
the 300 ms default, including under 120 ms main-thread stalls.

Two things the page has to provide: HTTPS (or `localhost`), because Safari
offers AudioWorklet only in a secure context; and a tap, because browsers
start audio only from a user gesture. `webaudio.Open` listens for that tap
itself.

`webaudio.Open` also works inside a Web Worker, which is where `lg -w` runs a
let-go program. The worker has no AudioContext, so it renders into the shared
ring and posts it to the page, where `webaudio/page.js` plays it. Load that
script before the runtime's own: it wraps the `Worker` constructor to listen on
every worker the page creates. Worker mode needs a cross-origin isolated page.

In worker mode, a program that blocks on input silences the music. let-go's
`term/read-key` under `lg -w` waits on the key ring with no timeout, which
parks the whole worker, so the goroutine that renders stops until a key
arrives ([nooga/let-go#1086](https://github.com/nooga/let-go/issues/1086)).
Until that is fixed, a prompt that should keep the music playing can poll
`term/key-pending?` with a short `sleep` between checks, which lets the
renderer run.

An `lg -w` bundle built with `-w-audio` carries let-go's own browser audio
([nooga/let-go#1112](https://github.com/nooga/let-go/pull/1112), this same
design moved into let-go), and `letgo.Music` then plays into its mix, beside
the program's `audio/tone` and `audio/sample` sounds. Such a bundle needs no
`page.js`. Its queue is the seam's: `LETGO_AUDIO_QUEUE`, or
`audio.Default().Configure` from Go, so `undertone/set-queue` does nothing
there. Without `-w-audio`, and on undertone's own example pages, the music
keeps `webaudio`.

## Building

Builds need no cgo. `CGO_ENABLED=0` works for macOS, for Linux (PulseAudio
through a pure-Go client, or ALSA loaded through purego), and for
`GOOS=js GOARCH=wasm`. oto is pinned at v3.5.1 and is used only natively.
The let-go binding avoids reflection-boxed natives, so it also runs under
TinyGo. A wasm build that runs a let-go VM (a page bridge, for instance) needs
a larger goroutine stack than TinyGo's default: build it with
`-stack-size=1MB`. Without it, TinyGo 0.43 reports a stack overflow once the
program goes idle, or hangs the page with no message at all.

The studio and the designer build with TinyGo too: `just studio-tinygo` and
`just designer-tinygo`. Their wasm is about 2.5 MB rather than 6, and they
render the same samples as the Go build (every built-in shot, and a take over
the bed, hash the same, TinyGo 0.45, 2026-12-18). CI builds both with TinyGo.

## History

Extracted on 2026-10-09 from a private workspace, where it began as
`sointu-homage` on 2026-08-14. The commit history is preserved.

## Thanks

To [jasalt](https://github.com/jasalt), whose
[govertone](https://github.com/jasalt/govertone), an experiment pairing Sointu
with let-go shared in the Clojurians Slack `#let-go` channel in July 2026,
introduced Sointu to this project and prompted it. To
[vsariola](https://github.com/vsariola) for Sointu itself. And to
[Overtone](https://github.com/overtone/overtone)
([overtone.github.io](https://overtone.github.io/)), the Clojure live-coding
environment built on SuperCollider, which govertone set out to echo on Sointu.
undertone's name plays on Overtone, and it keeps Overtone's split: a Lisp to
steer, an engine to make the samples.

## License

MIT; see [LICENSE](LICENSE).
