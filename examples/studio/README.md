# studio

Shape a one-shot, a lead or a palette by ear, and take it away as the EDN map
`undertone/register-shot`, `register-lead` or `register-palette` reads.

```sh
just studio        # builds main.wasm, copies wasm_exec.js, serves on :8374
```

The page carries its own guide (the **How to use the studio** panel, open on
a first visit). In short:

1. **play** starts a mood's bed. The **library** lists every palette, lead
   and shot; click one to open it. Opening a sound puts it in the editor and
   leaves the bed alone. The **playing** line names the mood's palette and the
   lead its seed picks; click either to open it. **▶ play in the bed**, on the
   editing line, plays the open palette or lead in place of the mood's, and
   **back to** on the playing line undoes it. The pads, ♫ and solo put it in
   the bed while they play. Clicking a name opens it; a built-in becomes your own copy under a new name on your first edit, and shift-click copies it at once.
   A palette is a set of **slots** (drone, fifth, pad, air, pulse, bass and
   the drum lanes), each holding a built-in patch by name (`bass → pluck`) or
   units of its own; pick a slot to edit what it holds. The line above the
   units says what is open, and an edited slot can go back to its built-in.
   **Patches** are the sounds slots and leads are built from. Open one from
   the library (or **open** beside a slot's patch) to edit it on its own; it
   plays as a lead of one gate row. Your first edit registers a copy
   (`haze-2`), and the picker in the PATCH heading puts it in a slot or under
   a lead, by name: every palette and lead that names it follows later edits.
2. Edit the units. The bars after each unit show the stack after it runs:
   signal (from an `osc` or `pluck`) or control (from an `env` or `lfo`).
3. Every edit registers the sound, so you hear it at once: a shot on keys
   1–8 (scale degrees of the bed), a lead or palette in the bed's place,
   **solo** to hear it alone. A refused edit names the unit and keeps the last
   good version playing.
4. **download** or **copy** the EDN; **import pasted EDN** brings one back.

The studio plays a mood but doesn't edit one: moods are written in the
Designer (`just designer`), and a mood names the palette and leads made here.

In a game:

```clojure
(undertone/register-shot (read-string (slurp "sfx/zap.edn")))
(undertone/trigger {:shot :shot/zap :degree 2})
```

A click on a layer's name under the meters mutes that layer, and another
brings it back.

TAKE EDN (beside a shot's EDN) holds a take: shot maps, if any, then a
vector of `undertone/trigger` maps. It applies after a pause, registering
the shot maps it holds, and a typo keeps the last good take playing. To try
changes to a sound and hear each one:

- **fork** puts a copy of the open shot there under a new name, with a take
  that plays it, so the patch and the take are edited together and the
  original stays as it was.
- **auto-play** (on by default) plays the take after each edit applies,
  cutting the one before.
- The line under the box gives the take's peak and max LUFS, alone and until
  silent, beside the take the round of edits started from. A trigger's
  `:gain` is 0 to 4: the engine clamps anything above 4 to 4 without an error
  (a game's numbers can't be refused), and the line says when that happens.
- **revert** goes back to that take; **discard** drops the edit and the keys
  play the open shot again. The box is kept in this browser until discarded,
  and **download** saves it as `take.edn`.

A page that embeds the studio's wasm for its offline renders (as a game's sfx
board does) sets the room under them with `deriveSpec(mood, seed, level,
tension)`, then `setParameters(value, "now")` and `musicGain(0)`; v0.4.0
dropped the older single `bed()` call.

The THEME section holds an authored theme as the map `undertone/play-theme`
takes, `{:grids [{:lead [...] :bass [...] :pulse [...] :drums [...] :bed true}]
:then :generate}`. It opens on the xsofy title's notes, over whatever bed is
set; **load xsofy title with its game bed** also sets the mood, level, tension
and seed the game stages for its title screen, which fix the tempo, key and
lead instrument. Edit it or paste one in,
a `(def ...)` from a game's source too, and it applies after a pause; copy takes
it back out. Its play button cycles once, loop, stop, as ♫ does, and plays over
the bed as it is, so through a lead or palette being edited. **without bed**
plays the theme's lead, bass and drums alone. A theme whose `:then` is
`:silence` ends in that silence for a moment before the bed returns.

`#theme=<JSON>` links a theme into that section, with the bed to play it over:
`{name, grids: [{lead, bass, pulse, drums, bed}], then, mood, level, tension,
seed, mute}`. The grids are as `undertone/play-theme` takes them, with one
shorthand to keep a link short: `lead` and `bass` may each be a string of
digits, a scale degree per step with 0 a rest, and `pulse` a string of 0s and
1s. `mute` is a list of layer names,
and a seed past 2^53 must be a decimal string. Only `grids` is required, and a
link with a bad value changes nothing. A theme link scrolls to the section.

Other pages can link a sound in: `#shot=<EDN>` (or `lead=`, `palette=`)
imports it; `shot=` may repeat, for a take of several shots, and the first
opens, `mood=`, `level=`, `tension=` and `seed=` set the room it was made in, `pan-law=` (`linear` or `equal-power`) the law it was panned under, and `&take=<JSON>` adds a button that plays a take, a vector of
`undertone/trigger` maps (`shot`, `note` or `degree` and `octave`, `gain`,
`pan`, `delay-ms`, `send`, `verb`, `seed`, `group`; a seed may be a decimal string, as a full 64-bit one must be). The same take goes to `undertoneStudio.trigger`,
and `undertoneStudio.render(take, secs)` renders it offline over the bed as
interleaved stereo float samples, for a waveform. `measure(take, secs)` returns
the sfx board's numbers for it (hash, peak, envelopes, max LUFS, length; on the
16-bit samples), and `hash(take, secs)` the hash alone, for a cache. All three
build one `engine.Take`, so they always describe the same render.

`main.go` is the page's bridge to the engine (`window.undertoneStudio`); the
unit table in `index.html` mirrors the ranges `engine.UnitSpec` validates. The
stack bars are not a copy: the page asks the engine for them (`stack(units)`,
which is `engine.StackTrace`).
