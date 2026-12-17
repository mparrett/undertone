package engine

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
)

// Palettes and leads a game registered, beside the built-in ones. A game
// registers on its own thread while another derives, hence the lock; the
// audio thread never takes it, since Params carries the patches themselves.
// A registration replaces a name's patches with new ones and never changes
// them in place, so a Params holding the old ones plays them unchanged.
var (
	regMu      sync.RWMutex
	paletteReg = map[string]regPalette{}
	leadReg    = map[string]regLead{}
)

// Patches a game registered, under their own lock: a palette or lead is built
// while regMu is held for registering it again when a patch it names changes
// (RegisterPatch), and the build looks patches up.
var (
	patchMu  sync.RWMutex
	patchReg = map[string]Patch{}
	// patchGen counts patch registrations, so a palette or lead built while
	// one ran is built again rather than stored with the old units
	patchGen atomic.Uint64
)

type regPalette struct {
	pal  Palette
	spec PaletteSpec // as it reads back: units filled in, default lanes marked
	// ref is the spec to build it from again when a registered patch it
	// names changes: whole (no Base), and naming those patches, not their units
	ref PaletteSpec
}

type regLead struct {
	def  leadDef
	spec LeadSpec
	ref  LeadSpec // as for a palette's
}

// lookupPatch finds a built-in patch, then a registered one; the names don't
// overlap (RegisterPatch).
func lookupPatch(name string) (Patch, bool) {
	if p, ok := builtinPatch(name); ok {
		return p, true
	}
	patchMu.RLock()
	defer patchMu.RUnlock()
	p, ok := patchReg[name]
	return p, ok
}

// registeredPatch reports whether a game registered the name as a patch.
func registeredPatch(name string) bool {
	patchMu.RLock()
	defer patchMu.RUnlock()
	_, ok := patchReg[name]
	return ok
}

// lookupPalette finds a registered palette first, then a built-in, so a
// game that registers a built-in's name replaces it everywhere that name is
// heard: in the moods built on it, and at :palette.
func lookupPalette(name string) (Palette, bool) {
	regMu.RLock()
	r, ok := paletteReg[name]
	regMu.RUnlock()
	if ok {
		return r.pal, true
	}
	p, ok := palettes[name]
	return p, ok
}

func lookupLead(name string) (leadDef, bool) {
	if d, ok := leadLib[name]; ok {
		return d, true
	}
	regMu.RLock()
	defer regMu.RUnlock()
	r, ok := leadReg[name]
	return r.def, ok
}

// registeredNames lists a registry's names, sorted.
func registeredNames[T any](reg map[string]T) []string {
	regMu.RLock()
	defer regMu.RUnlock()
	return registeredNamesLocked(reg)
}

// registeredNamesLocked is registeredNames for a caller holding the
// registry's own lock.
func registeredNamesLocked[T any](reg map[string]T) []string {
	names := make([]string, 0, len(reg))
	for n := range reg {
		names = append(names, n)
	}
	sort.Strings(names)
	return names
}

var trackNames = [...]string{"drone", "fifth", "pad", "air", "pulse", "bass"}
var laneNames = [nDrums]string{"kick", "clap", "shaker"}

// tracks lists the spec's track patches in track order.
func (s *PaletteSpec) tracks() []*PatchSpec {
	return []*PatchSpec{&s.Drone, &s.Fifth, &s.Pad, &s.Air, &s.Pulse, &s.Bass}
}

func (pl *Palette) tracks() []*Patch {
	return []*Patch{&pl.Drone, &pl.Fifth, &pl.Pad, &pl.Air, &pl.Pulse, &pl.Bass}
}

// RegisterPalette makes a spec a palette a mood can name (MoodSpec.Palette,
// :palette), replacing an earlier registration of that name. It reports an
// error, and registers nothing, for a patch the synth could not run safely or
// a Base it does not have.
//
// A built-in palette's name may be registered: the game's palette then
// stands in for the built-in wherever that name is heard, in every mood
// built on it (meadow and village use overworld's) and at :palette, and
// PaletteSpecByName reads it. Base names the palette to start from: every
// track the spec leaves empty is the base's, and with no kit lane set, so is
// the kit. A Base of the spec's own name is the built-in, so "dungeon with
// my bass" is {Name: dungeon, Base: dungeon, Bass: ...}; for a name no
// built-in has, it is the earlier registration, edited. The base is read as
// it is at registration; the registered palette does not follow it after.
//
// A patch is its units, or with no units, the patch its Name names: a
// built-in ("pad", "kick"; PatchNames lists them) or one RegisterPatch
// registered, which the palette then follows. A patch with both must build
// that patch exactly, so a spec read from a built-in
// palette registers as it reads; one whose units were edited needs a new
// name, or none. The lead track's sound is a lead's, so a game's own is
// registered with RegisterLead. A kit lane left zero, or marked Default,
// plays the default kit's; a Default lane naming any other sound is refused.
// The bass, unlike the bed's tracks, may be left empty: a theme's bass then
// plays gridBass, the string pluck, and reads back naming it; with a Base, an
// empty bass is the base's, so name pluck outright for the string. A bass that
// builds exactly that patch is stored as the default, so a palette
// registered from its own spec equals the one it copies.
//
// A music patch is held to a one-shot's bounds but two: its release may run
// to 10 s and its out gain to 4 (musicBounds), as the built-in beds need.
func RegisterPalette(s PaletteSpec) error {
	for {
		gen := patchGen.Load()
		pl, spec, ref, err := s.build()
		if err != nil {
			return fmt.Errorf("palette %q: %w", s.Name, err)
		}
		regMu.Lock()
		if patchGen.Load() == gen {
			paletteReg[s.Name] = regPalette{pl, spec, ref}
			regMu.Unlock()
			return nil
		}
		regMu.Unlock()
	}
}

// slots lists the spec's track and kit-lane patches.
func (s *PaletteSpec) slots() []*PatchSpec {
	out := s.tracks()
	for i := range s.Kit {
		out = append(out, &s.Kit[i].PatchSpec)
	}
	return out
}

// names reports whether the palette plays the patch by its name, so that
// registering the patch again reaches it.
func (s PaletteSpec) names(patch string) bool {
	for _, ps := range s.slots() {
		if ps.Name == patch && len(ps.Units) == 0 {
			return true
		}
	}
	return false
}

// build checks the spec and builds its palette, the spec as it will read
// back, and the spec to build it from again (regPalette.ref).
func (s PaletteSpec) build() (Palette, PaletteSpec, PaletteSpec, error) {
	pl, out, err := s.buildOnly()
	if err != nil {
		return pl, out, PaletteSpec{}, err
	}
	// out is whole, as ref must be; a patch a game registered is kept by its
	// name, so that registering the patch again reaches this palette
	ref := out
	for _, ps := range ref.tracks() {
		if registeredPatch(ps.Name) {
			ps.Units = nil
		}
	}
	for i := range ref.Kit {
		if registeredPatch(ref.Kit[i].Name) {
			ref.Kit[i].Units = nil
		}
	}
	return pl, out, ref, nil
}

func (s PaletteSpec) buildOnly() (Palette, PaletteSpec, error) {
	var pl Palette
	out := PaletteSpec{Name: s.Name}
	if !validName(s.Name) {
		return pl, out, fmt.Errorf("a palette needs a name of letters, digits and dashes, as a keyword")
	}
	if s.Base != "" {
		base, ok := PaletteSpecByName(s.Base)
		if s.Base == s.Name {
			// its own name: the built-in it stands in for, or with none, the
			// game's earlier registration, which this one then edits
			if b, isBuiltin := builtinPaletteSpec(s.Base); isBuiltin {
				base, ok = b, true
			}
		}
		if !ok {
			return pl, out, fmt.Errorf("unknown base palette %q", s.Base)
		}
		s = s.over(base)
	}
	dst, read := pl.tracks(), out.tracks()
	for i, ps := range s.tracks() {
		if ps == &s.Bass && ps.Name == "" && len(ps.Units) == 0 {
			// unlike the bed's, a bass may be left out: it plays the
			// default, and reads back as it
			*read[i] = patchSpec(gridBass)
			continue
		}
		p, err := ps.build()
		if err != nil {
			return pl, out, fmt.Errorf("%s: %w", trackNames[i], err)
		}
		*read[i] = PatchSpec{ps.Name, unitSpecs(p)}
		if ps == &s.Bass && reflect.DeepEqual(p, gridBass) {
			// the default named outright stays the default, so a palette
			// copied from its EDN equals the one it copies
			continue
		}
		*dst[i] = p
	}
	// As in every built-in bank, so lg's partial :lead :none can put it
	// back without knowing which bank is playing (mergeParams).
	pl.Lead = bell
	for i, d := range s.Kit {
		k := drumKit[i]
		if d.Default || d.zero() && d.Note == 0 {
			// as read back, a default lane names the default kit's sound;
			// any other sound on it is a mistake, not a lane to drop
			if !d.zero() || d.Note != 0 {
				p, err := d.PatchSpec.build()
				if err != nil || !samePatch(p, k.patch) || d.Note != k.note {
					return pl, out, fmt.Errorf("kit %s: a Default lane plays the default kit's %s at %d; clear Default to play another", laneNames[i], laneNames[i], k.note)
				}
			}
			out.Kit[i] = DrumSpec{patchSpec(k.patch), k.note, true}
			continue
		}
		p, err := d.PatchSpec.build()
		if err != nil {
			return pl, out, fmt.Errorf("kit %s: %w", laneNames[i], err)
		}
		if d.Note < minNote || d.Note > maxNote {
			return pl, out, fmt.Errorf("kit %s: note %d: want %d to %d", laneNames[i], d.Note, minNote, maxNote)
		}
		pl.Kit[i] = drumSound{p, d.Note}
		out.Kit[i] = DrumSpec{PatchSpec{d.Name, unitSpecs(p)}, d.Note, false}
	}
	return pl, out, nil
}

// RegisterLead makes a spec a lead a mood can name (MoodSpec.Leads, :lead),
// replacing an earlier registration of that name. It reports an error, and
// registers nothing, for a built-in lead's name, a gate outside 1 to 16 rows,
// or a patch the synth could not run safely, held to RegisterPalette's
// bounds. A registered lead is unmeasured: the generator plays it at trim 1
// (leadGain), so its patch's out gain sets its level.
func RegisterLead(s LeadSpec) error {
	for {
		gen := patchGen.Load()
		d, err := s.build()
		if err != nil {
			return fmt.Errorf("lead %q: %w", s.Name, err)
		}
		regMu.Lock()
		if patchGen.Load() == gen {
			leadReg[s.Name] = s.reg(d)
			regMu.Unlock()
			return nil
		}
		regMu.Unlock()
	}
}

// RegisterPatch makes units a patch that a palette's track or kit lane
// (PatchSpec.Name) and a lead (LeadSpec.Patch) can name, replacing an
// earlier registration of that name, so a game can write a sound once and
// use it in several palettes and leads. It reports an error, and registers
// nothing, for a built-in patch's name or a patch the synth could not run
// safely, held to RegisterPalette's bounds.
//
// Registering it again retunes every registered palette and lead that names
// it; a mood hears the change at its next derive (set-parameters), as it
// would a palette registered again. One that gives the patch's units with its
// name, as a spec read back does, is checked against them when registered
// and then follows the patch like one naming it alone.
func RegisterPatch(s PatchSpec) error {
	if !validName(s.Name) {
		return fmt.Errorf("a patch needs a name of letters, digits and dashes, as a keyword")
	}
	if _, ok := builtinPatch(s.Name); ok {
		return fmt.Errorf("patch %q: a built-in patch has that name", s.Name)
	}
	p, err := buildPatch(s.Units, musicBounds)
	if err != nil {
		return fmt.Errorf("patch %q: %w", s.Name, err)
	}

	regMu.Lock()
	defer regMu.Unlock()
	// A palette registered before the patch may already use its name for
	// units of its own. The same units make it a palette that names the
	// patch; others would leave it holding a name that means something else,
	// whose read-back no longer registers, so the patch is refused.
	for n, r := range paletteReg {
		for _, ps := range r.ref.slots() {
			if ps.Name != s.Name || len(ps.Units) == 0 {
				continue
			}
			if own, err := buildPatch(ps.Units, musicBounds); err != nil || !reflect.DeepEqual(own, p) {
				return fmt.Errorf("patch %q: palette %q already gives that name to units of its own; rename one of them", s.Name, n)
			}
		}
	}
	for n, r := range paletteReg {
		follows := false
		for _, ps := range r.ref.slots() {
			if ps.Name == s.Name && len(ps.Units) != 0 {
				ps.Units, follows = nil, true
			}
		}
		if follows {
			paletteReg[n] = r // r is a copy; its ref now names the patch
		}
	}
	// the generation moves before the patch can be seen, so a palette or lead
	// built from the old one meanwhile is built again (RegisterPalette)
	patchMu.Lock()
	patchGen.Add(1)
	patchReg[s.Name] = p
	patchMu.Unlock()

	var errs []error
	for n, r := range paletteReg {
		if !r.ref.names(s.Name) {
			continue
		}
		pl, spec, _, err := r.ref.build()
		if err != nil {
			errs = append(errs, fmt.Errorf("palette %q: %w", n, err))
			continue
		}
		paletteReg[n] = regPalette{pl, spec, r.ref}
	}
	for n, r := range leadReg {
		if r.ref.Patch != s.Name || len(r.ref.Units) != 0 {
			continue
		}
		d, err := r.ref.build()
		if err != nil {
			errs = append(errs, fmt.Errorf("lead %q: %w", n, err))
			continue
		}
		leadReg[n] = r.ref.reg(d)
	}
	return errors.Join(errs...)
}

// reg is the registry's entry for a lead built from s: the spec as it reads
// back, and, for a lead playing a registered patch, that patch by name.
func (s LeadSpec) reg(d leadDef) regLead {
	spec := LeadSpec{PatchSpec: PatchSpec{s.Name, unitSpecs(d.patch)}, Gate: s.Gate, Patch: s.Patch}
	ref := spec
	if registeredPatch(s.Patch) {
		ref.Units = nil
	}
	return regLead{d, spec, ref}
}

func (s LeadSpec) build() (leadDef, error) {
	if !validName(s.Name) {
		return leadDef{}, fmt.Errorf("a lead needs a name of letters, digits and dashes, as a keyword")
	}
	if s.Name == "none" { // lg's :lead :none, the absence of a lead
		return leadDef{}, fmt.Errorf("none means no lead")
	}
	if _, ok := leadLib[s.Name]; ok {
		return leadDef{}, fmt.Errorf("a built-in lead has that name")
	}
	if s.Gate < 1 || s.Gate > rows {
		return leadDef{}, fmt.Errorf("gate %d rows: want 1 to %d", s.Gate, rows)
	}
	if s.Patch != "" {
		// the lead plays a named patch, built-in or registered: its units,
		// if it gives them too, must be that patch's
		p, err := PatchSpec{s.Patch, s.Units}.build()
		if err != nil {
			return leadDef{}, err
		}
		return leadDef{s.Name, p, s.Gate}, nil
	}
	p, err := buildPatch(s.Units, musicBounds)
	if err != nil {
		return leadDef{}, err
	}
	return leadDef{s.Name, p, s.Gate}, nil
}

func builtinPatch(name string) (Patch, bool) {
	for _, n := range namedPatches {
		if n.name == name {
			return n.p, true
		}
	}
	return nil, false
}

func (ps PatchSpec) zero() bool { return ps.Name == "" && len(ps.Units) == 0 }

// build builds a palette's patch. A named patch, built-in or registered,
// comes back as itself, not a copy: a voice sounding it carries on legato
// across a change to a palette that shares it (Voice.trigger, samePatch).
func (ps PatchSpec) build() (Patch, error) {
	np, named := lookupPatch(ps.Name)
	if len(ps.Units) == 0 {
		if named {
			return np, nil
		}
		return nil, fmt.Errorf("patch %q: want units, or the name of a patch, built-in or registered", ps.Name)
	}
	p, err := buildPatch(ps.Units, musicBounds)
	if err != nil {
		return nil, err
	}
	if named {
		if !reflect.DeepEqual(p, np) {
			return nil, fmt.Errorf("the units differ from the patch %q: rename the patch, or clear its name", ps.Name)
		}
		return np, nil
	}
	return p, nil
}

func (ps PatchSpec) clone() PatchSpec {
	units := slices.Clone(ps.Units)
	for i := range units {
		units[i].Args = slices.Clone(units[i].Args)
	}
	return PatchSpec{ps.Name, units}
}

// over fills what s leaves empty from base: each track, and the kit when s
// sets no lane.
func (s PaletteSpec) over(base PaletteSpec) PaletteSpec {
	base = base.clone()
	for i, ps := range s.tracks() {
		if ps.zero() {
			*ps = *base.tracks()[i]
		}
	}
	if s.noKit() {
		s.Kit = base.Kit
	}
	return s
}

// noKit is whether the spec sets no kit lane.
func (s PaletteSpec) noKit() bool {
	for _, d := range s.Kit {
		if !d.zero() || d.Note != 0 || d.Default {
			return false
		}
	}
	return true
}

func (s PaletteSpec) clone() PaletteSpec {
	for _, ps := range s.tracks() {
		*ps = ps.clone()
	}
	for i := range s.Kit {
		s.Kit[i].PatchSpec = s.Kit[i].PatchSpec.clone()
	}
	return s
}

// EDN writes the spec as an lg map, the form undertone/register-palette
// takes. A patch that is a built-in is written as its name.
func (s PaletteSpec) EDN() string {
	var b strings.Builder
	fmt.Fprintf(&b, "{:name :%s", s.Name)
	if s.Base != "" {
		fmt.Fprintf(&b, " :base :palette/%s", s.Base)
	}
	for i, ps := range s.tracks() {
		if s.Base != "" && ps.zero() {
			continue // the base's
		}
		fmt.Fprintf(&b, "\n :sound/%s %s", trackNames[i], ps.edn(len(trackNames[i])+9))
	}
	if s.Base != "" && s.noKit() {
		b.WriteString("}")
		return b.String()
	}
	b.WriteString("\n :kit [")
	for i, d := range s.Kit {
		if i > 0 {
			b.WriteString("\n       ")
		}
		if d.Default {
			b.WriteString(":default")
			continue
		}
		head := fmt.Sprintf("{:note %d :patch ", d.Note)
		fmt.Fprintf(&b, "%s%s}", head, d.edn(7+len(head)))
	}
	b.WriteString("]}")
	return b.String()
}

// EDN writes the patch as an lg map, the form undertone/register-patch takes.
func (ps PatchSpec) EDN() string {
	return fmt.Sprintf("{:name :%s\n :patch %s}", ps.Name, unitsEDN(ps.Units, "         "))
}

// EDN writes the spec as an lg map, the form undertone/register-lead takes.
func (s LeadSpec) EDN() string {
	if s.Patch != "" {
		return fmt.Sprintf("{:name :%s :gate %d :patch :patch/%s}", s.Name, s.Gate, s.Patch)
	}
	return fmt.Sprintf("{:name :%s :gate %d\n :patch %s}", s.Name, s.Gate, unitsEDN(s.Units, "         "))
}

// edn writes a palette's patch, starting at column col: a built-in as its
// name, else its units, in a map with its name if it has one.
func (ps PatchSpec) edn(col int) string {
	if np, ok := lookupPatch(ps.Name); ok {
		p, err := buildPatch(ps.Units, musicBounds)
		if len(ps.Units) == 0 || err == nil && reflect.DeepEqual(p, np) {
			return ":patch/" + ps.Name
		}
	}
	if ps.Name == "" {
		return unitsEDN(ps.Units, strings.Repeat(" ", col+1))
	}
	head := fmt.Sprintf("{:name :%s :patch ", ps.Name)
	return head + unitsEDN(ps.Units, strings.Repeat(" ", col+len(head)+1)) + "}"
}
