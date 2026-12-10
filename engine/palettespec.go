package engine

// PatchSpec is a patch as data, in the unit form a ShotSpec uses, under the
// name the engine knows it by.
type PatchSpec struct {
	Name  string
	Units []UnitSpec
}

// DrumSpec is one lane of a drum kit: its patch and the note it plays.
// Default marks a lane the palette leaves to the default kit, which is what
// plays there (Params.sound) and what a change to the default kit reaches.
type DrumSpec struct {
	PatchSpec
	Note    int
	Default bool
}

// PaletteSpec is a palette as data: the patch each track plays and the drum
// kit's lanes (kick, clap, shaker). PaletteSpecByName reads one, and
// RegisterPalette makes one a mood can name, as RegisterShot does a shot.
//
// The lead track has no field: its patch is the lead's (ApplyLead,
// LeadSpecByName), and with no lead, every palette's is the bell lead's
// (Palette.Lead), so `:lead :none` can restore it without knowing the bank.
type PaletteSpec struct {
	Name string
	// Base names a palette to start from, for a spec that changes only some
	// tracks (RegisterPalette). A spec read back has none: it is whole.
	Base                          string
	Drone, Fifth, Pad, Air, Pulse PatchSpec
	// Bass is what a theme's bass lane plays; empty, the default string bass.
	Bass PatchSpec
	Kit  [nDrums]DrumSpec
}

// LeadSpec is a lead as data: the patch the seed's pick puts on the lead
// track, and its gate in grid rows (sustained leads hold more than one).
type LeadSpec struct {
	PatchSpec
	Gate int
	// Patch names the patch the lead plays, built-in or registered
	// (RegisterPatch), for a lead that leaves Units empty. A registered one
	// is followed: registering it again retunes the lead. A spec read back
	// has the units too, which must then build that patch exactly.
	Patch string
}

// namedPatches names the built-in patches. A Patch is a slice with no name
// of its own, and palettes and leads share the package's vars, so the name
// is found by the backing array.
var namedPatches = []struct {
	name string
	p    Patch
}{
	{"drone", drone}, {"pad", pad}, {"bell", bell}, {"air", air}, {"pulse", pulse},
	{"bed", bed}, {"breeze", breeze}, {"veil", veil}, {"haze", haze},
	{"rust", rust}, {"smear", smear}, {"hiss", hiss}, {"grind", grind},
	{"abyss", abyss}, {"murk", murk}, {"rumble", rumble},
	{"chime", chime}, {"clang", clang}, {"kalimba", kalimba}, {"reed", reed}, {"pluck", pluck},
	{"kick", kick}, {"clap", clap}, {"shaker", shaker}, {"slam", slam}, {"clank", clank}, {"tick", tick},
}

// PatchNames lists the built-in patches, the names a palette's slot can
// hold (PatchSpec.Name) and a lead can play (LeadSpec.Patch): the built-in
// ones in the engine's order, then the registered ones, sorted. The built-in
// leads are built on some of them, under the same names.
func PatchNames() []string {
	out := make([]string, len(namedPatches))
	for i, n := range namedPatches {
		out[i] = n.name
	}
	patchMu.RLock()
	defer patchMu.RUnlock()
	return append(out, registeredNamesLocked(patchReg)...)
}

// PatchSpecByName returns a built-in or registered patch as data.
func PatchSpecByName(name string) (PatchSpec, bool) {
	p, ok := lookupPatch(name)
	if !ok {
		return PatchSpec{}, false
	}
	return PatchSpec{name, unitSpecs(p)}, true
}

func patchName(p Patch) string {
	for _, n := range namedPatches {
		if len(n.p) == len(p) && len(p) > 0 && &n.p[0] == &p[0] {
			return n.name
		}
	}
	return ""
}

// unitSpecs converts a patch to its units as data.
func unitSpecs(p Patch) []UnitSpec {
	out := make([]UnitSpec, len(p))
	for i, u := range p {
		us := UnitSpec{Op: opNames[u.op], Args: append([]float64(nil), u.p[:opArgs[u.op]]...)}
		if u.op == opOsc {
			us.Shape = shapeNames[int(u.p[1])]
			us.Args = []float64{u.p[0], u.p[2], u.p[3]}
		}
		out[i] = us
	}
	return out
}

func patchSpec(p Patch) PatchSpec { return PatchSpec{patchName(p), unitSpecs(p)} }

// PaletteSpecByName returns a registered or built-in palette as data, the
// registered one first, as a mood finds it. A lane the palette's kit leaves
// empty plays the default kit's (Params.sound); its spec holds that lane,
// marked Default.
func PaletteSpecByName(name string) (PaletteSpec, bool) {
	regMu.RLock()
	r, ok := paletteReg[name]
	regMu.RUnlock()
	if ok {
		return r.spec.clone(), true
	}
	return builtinPaletteSpec(name)
}

// builtinPaletteSpec is a built-in palette as data, whether or not a game's
// palette stands in for it.
func builtinPaletteSpec(name string) (PaletteSpec, bool) {
	pl, ok := palettes[name]
	if !ok {
		return PaletteSpec{}, false
	}
	s := PaletteSpec{
		Name:  name,
		Drone: patchSpec(pl.Drone), Fifth: patchSpec(pl.Fifth), Pad: patchSpec(pl.Pad),
		Air: patchSpec(pl.Air), Pulse: patchSpec(pl.Pulse), Bass: patchSpec(pl.bass()),
	}
	for i, d := range pl.Kit {
		def := d.patch == nil
		if def {
			d = drumKit[i]
		}
		s.Kit[i] = DrumSpec{patchSpec(d.patch), d.note, def}
	}
	return s, true
}

// LeadSpecByName returns a lead, one of LeadNames, as data.
func LeadSpecByName(name string) (LeadSpec, bool) {
	if d, ok := leadLib[name]; ok {
		return LeadSpec{PatchSpec: patchSpec(d.patch), Gate: d.gate}, true
	}
	regMu.RLock()
	defer regMu.RUnlock()
	r, ok := leadReg[name]
	return LeadSpec{PatchSpec: r.spec.clone(), Gate: r.spec.Gate, Patch: r.spec.Patch}, ok
}
