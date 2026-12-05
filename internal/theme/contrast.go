package theme

import (
	"math"
	"regexp"
	"slices"

	"github.com/claytoncasey01/conn/internal/js"
)

// MaxWash and MaxOrb are the strongest wash and orb a theme's colors paint.
const (
	MaxWash = 0.16
	MaxOrb  = 0.22

	bloomShare  = 0.2
	fixedPlaces = 2

	minTextContrast  = 4.5
	minMutedContrast = 3
	minLineContrast  = 1.5

	orbSoft      = 0.5
	orbBright    = 1
	patternLines = 0.09
	patternDots  = 0.3
)

const (
	slotBg    = "bg"
	slotPanel = "panel"
	slotRaise = "raise"
	slotAc    = "ac"
	slotTx    = "tx"
	slotMu    = "mu"
	slotEdge  = "edge"
	slotLine2 = "line2"
)

const (
	glassDefaultTint     = 0.55
	glassDefaultSaturate = 1
)

type glassLight struct{ tone, sheen, edgeGlow float64 }

const maxGlassFilters = 2

const (
	lightTone     = 0.06
	lightSheen    = 0.32
	lightEdgeGlow = 0.14
	darkTone      = -0.1
	darkSheen     = 0.1
	darkEdgeGlow  = 0.04
)

func glassLightOf(mode string) glassLight {
	if mode == ModeDark {
		return glassLight{tone: darkTone, sheen: darkSheen, edgeGlow: darkEdgeGlow}
	}

	return glassLight{tone: lightTone, sheen: lightSheen, edgeGlow: lightEdgeGlow}
}

var varReference = regexp.MustCompile(`var\(--([a-z-]+)\)`)

func minimum(name string) float64 {
	switch name {
	case slotLine2:
		return minLineContrast
	case slotMu:
		return minMutedContrast
	}

	return minTextContrast
}

type pair struct{ fg, on string }

func pairs() []pair {
	return []pair{
		{fg: slotTx, on: slotBg},
		{fg: slotTx, on: slotPanel},
		{fg: slotTx, on: slotRaise},
		{fg: "onac", on: slotAc},
		{fg: slotLine2, on: slotPanel},
		{fg: slotMu, on: slotBg},
		{fg: slotMu, on: slotPanel},
	}
}

func washHues() []string {
	return []string{
		"warn", "bad", "ok", slotAc, slotEdge, "role-lead", "role-advisor", "role-agent", slotTx,
	}
}

func orbHues(tint string) []string {
	switch tint {
	case "accent":
		return []string{slotAc}
	case slotEdge:
		return []string{slotEdge}
	}

	return []string{slotEdge, "role-advisor", "role-lead", slotAc, "warn"}
}

func orbAmount(orbs string) float64 {
	switch orbs {
	case "soft":
		return orbSoft
	case "bright":
		return orbBright
	}

	return 0
}

func patternAlpha(backdrop string) float64 {
	switch backdrop {
	case "grid", "lines":
		return patternLines
	case "dots":
		return patternDots
	}

	return 0
}

func withAlpha(color RGBA, share float64) RGBA {
	color.A *= share

	return color
}

// CheckTheme parses theme.json text and holds it to the contrast gate against fallback.
func CheckTheme(text string, context Context, fallback *Manifest) (Manifest, []string) {
	manifest, errors := ParseManifest(text, context)
	if len(errors) > 0 {
		return manifest, errors
	}

	errors = CheckContrast(&manifest, fallback)
	if len(errors) > 0 {
		return Manifest{}, errors
	}

	return manifest, nil
}

// CheckContrast is the gate: one message per failing pair, naming the tokens.
func CheckContrast(manifest, fallback *Manifest) []string {
	variants := make([]*Variant, 0, 1+len(manifest.Accent.Variants))

	variants = append(variants, nil)
	for index := range manifest.Accent.Variants {
		variants = append(variants, &manifest.Accent.Variants[index])
	}

	out := make([]string, 0, len(manifest.Modes))

	for _, mode := range manifest.Modes {
		base := fallbackTokens(fallback, mode)
		own, _ := manifest.ModeTokens(mode)

		for _, variant := range variants {
			where := mode
			if variant != nil {
				where += " (" + variant.Name + ")"
			}

			tokens := merged(base, own, variant)
			out = append(out, gate(tokens, mode, where)...)
		}
	}

	return out
}

func fallbackTokens(fallback *Manifest, mode string) Tokens {
	for _, name := range []string{mode, ModeDark, ModeLight} {
		tokens, ok := fallback.ModeTokens(name)
		if ok {
			return tokens
		}
	}

	return nil
}

// Derived slots the theme leaves unset are painted from its own values, not the fallback's.
func merged(base, own Tokens, variant *Variant) map[string]string {
	tokens := map[string]string{}

	for _, layer := range []Tokens{base, own, variantTokens(variant)} {
		for _, token := range layer {
			tokens[token.Slot] = token.Value
		}
	}

	for _, derived := range DerivedSlots() {
		if setBy(own, variant, derived.Slot) {
			continue
		}

		value, ok := resolve(derived.Form, tokens)
		if ok {
			tokens[derived.Slot] = value

			continue
		}

		delete(tokens, derived.Slot)
	}

	return tokens
}

func variantTokens(variant *Variant) Tokens {
	if variant == nil {
		return nil
	}

	return variant.Tokens
}

func setBy(own Tokens, variant *Variant, slot string) bool {
	_, ownSets := own.Get(slot)
	if ownSets {
		return true
	}

	_, variantSets := variantTokens(variant).Get(slot)

	return variantSets
}

func resolve(form string, tokens map[string]string) (string, bool) {
	for _, match := range varReference.FindAllStringSubmatch(form, -1) {
		_, ok := tokens[match[1]]
		if !ok {
			return "", false
		}
	}

	return varReference.ReplaceAllStringFunc(form, func(reference string) string {
		name := varReference.FindStringSubmatch(reference)[1]

		return tokens[name]
	}), true
}

type surfaces struct {
	bg, panel, raise, ac             RGBA
	hasBg, hasPanel, hasRaise, hasAc bool
}

func gate(tokens map[string]string, mode, where string) []string {
	read := func(slot string) (RGBA, bool) {
		value := tokens[slot]
		if value == "" {
			return RGBA{}, false
		}

		return paintOf(value)
	}

	surface := paint(read, mode)

	out := lookContrast(tokens, mode, where, read, surface)

	for _, measured := range pairs() {
		out = append(out, pairProblem(measured, where, read, surface)...)
	}

	return out
}

func paint(read func(string) (RGBA, bool), mode string) surfaces {
	floor := RGBA{R: 0, G: 0, B: 0, A: 1}
	if mode == ModeLight {
		floor = RGBA{R: maxChannel, G: maxChannel, B: maxChannel, A: 1}
	}

	var surface surfaces

	page, painted := read(slotBg)
	if !painted {
		return surface
	}

	surface.bg, surface.hasBg = Composite(page, floor), true

	accent, painted := read(slotAc)
	if painted {
		surface.ac, surface.hasAc = Composite(accent, surface.bg), true
	}

	panel, painted := read(slotPanel)
	if !painted {
		return surface
	}

	surface.panel, surface.hasPanel = Composite(panel, surface.bg), true

	raise, painted := read(slotRaise)
	if painted {
		surface.raise, surface.hasRaise = Composite(raise, surface.panel), true
	}

	return surface
}

func (s surfaces) named(name string) (RGBA, bool) {
	switch name {
	case slotBg:
		return s.bg, s.hasBg
	case slotPanel:
		return s.panel, s.hasPanel
	case slotRaise:
		return s.raise, s.hasRaise
	}

	return s.ac, s.hasAc
}

func pairProblem(
	measured pair, where string, read func(string) (RGBA, bool), surface surfaces,
) []string {
	front, hasFg := read(measured.fg)
	back, hasOn := surface.named(measured.on)

	if !hasFg {
		return []string{where + ": " + measured.fg + " on " + measured.on +
			" cannot be measured, " + measured.fg + " has no usable value"}
	}

	if !hasOn {
		return []string{where + ": " + measured.fg + " on " + measured.on +
			" cannot be measured, " + measured.on + " has no usable value"}
	}

	ratio := Contrast(front, back)
	if ratio < minimum(measured.fg) {
		return []string{ratioProblem(where, measured.fg, measured.on, ratio)}
	}

	return nil
}

func ratioProblem(where, fg, on string, ratio float64) string {
	return where + ": " + fg + " on " + on + " is " + js.Fixed(ratio, fixedPlaces) +
		":1, needs at least " + js.Number(minimum(fg)) + ":1"
}

type look struct {
	tokens map[string]string
	where  string
	read   func(string) (RGBA, bool)
	text   RGBA
	muted  RGBA
	out    []string
}

func (l *look) check(ons []RGBA, what string) {
	for _, measured := range []struct {
		name string
		fg   RGBA
	}{{name: slotTx, fg: l.text}, {name: slotMu, fg: l.muted}} {
		ratio := math.Inf(1)
		for _, on := range ons {
			ratio = math.Min(ratio, Contrast(measured.fg, on))
		}

		if ratio < minimum(measured.name) {
			l.out = append(l.out, ratioProblem(l.where, measured.name, what, ratio))
		}
	}
}

func (l *look) hue(name string) (RGBA, bool) {
	color, ok := l.read(name)
	if ok {
		return color, true
	}

	_, set := l.tokens[name]
	if set {
		l.out = append(l.out, l.where+": the look's layers cannot be measured, "+name+
			" has no usable value")
	}

	return RGBA{}, false
}

func (l *look) share(slot string) float64 {
	value, ok := l.tokens[slot]
	if !ok {
		return 0
	}

	number := js.ToNumber(value)
	if math.IsNaN(number) {
		return 0
	}

	return math.Min(1, math.Max(0, number))
}

func lookContrast(tokens map[string]string, mode, where string, read func(string) (RGBA, bool),
	surface surfaces,
) []string {
	text, hasText := read(slotTx)
	muted, hasMuted := read(slotMu)

	ready := []bool{hasText, hasMuted, surface.hasBg, surface.hasPanel}
	if slices.Contains(ready, false) {
		return nil
	}

	measure := &look{
		tokens: tokens, where: where, read: read, text: text, muted: muted, out: nil,
	}
	pages := measure.pages(surface.bg)

	var cards []RGBA

	switch tokens["card-fill"] {
	case "wash":
		cards = measure.washes(append([]RGBA{surface.panel}, pages...))
	case "glass":
		cards = measure.glass(pages, glassLightOf(mode))
	default:
		cards = []RGBA{surface.panel}
	}

	measure.light(cards, glassLightOf(mode))

	bloom := measure.share("card-bloom")
	if bloom > 0 {
		edge := Composite(withAlpha(text, bloomShare*bloom), surface.panel)
		measure.check([]RGBA{edge}, "a card's edge under its bloom")
	}

	return measure.out
}

func (l *look) washes(ons []RGBA) []RGBA {
	var cards []RGBA

	for _, name := range washHues() {
		color, ok := l.hue(name)
		if !ok {
			continue
		}

		washed := make([]RGBA, 0, len(ons))
		for _, on := range ons {
			washed = append(washed, Composite(withAlpha(color, MaxWash), on))
		}

		cards = append(cards, washed...)
		l.check(washed, "the strongest card wash ("+name+")")
	}

	return cards
}

func (l *look) glass(pages []RGBA, light glassLight) []RGBA {
	panel, painted := l.read(slotPanel)
	if !painted {
		return nil
	}

	tint := l.amount("glass-tint", glassDefaultTint)
	boost := l.amount("glass-saturate", glassDefaultSaturate)
	tone := 1 + float64((boost-1)*light.tone)

	glassed := make([]RGBA, 0, maxGlassFilters*len(pages))
	for _, on := range pages {
		for _, behind := range glassFilter(on, boost, tone) {
			glassed = append(glassed, Composite(withAlpha(panel, tint), behind))
		}
	}

	l.check(glassed, "a glass card over the page")

	return glassed
}

func (l *look) light(cards []RGBA, light glassLight) {
	edgeLight := float64(l.amount("glass-edge", 0) * light.edgeGlow)
	sheen := float64(l.amount("card-sheen", 0) * light.sheen)

	if edgeLight <= 0 && sheen <= 0 {
		return
	}

	lit := make([]RGBA, 0, len(cards))
	for _, on := range cards {
		glowing := Composite(withAlpha(opaqueWhite(), edgeLight), on)
		lit = append(lit, Composite(withAlpha(opaqueWhite(), sheen), glowing))
	}

	l.check(lit, "a card under its edge light and highlight")
}

func (l *look) amount(slot string, fallback float64) float64 {
	value, ok := l.tokens[slot]
	if !ok {
		return fallback
	}

	number := js.ToNumber(value)
	if math.IsNaN(number) || math.IsInf(number, 0) {
		return fallback
	}

	return number
}

func (l *look) pages(page RGBA) []RGBA {
	bases := append([]RGBA{page}, l.wallpaper(page)...)

	backdrop, hasBackdrop := l.tokens["backdrop"]
	pattern := patternAlpha(backdrop)
	strength := l.share("backdrop-strength")
	orb := orbAmount(l.tokens["orbs"])

	edge, painted := l.read(slotEdge)
	if !painted {
		edge = l.muted
	}

	pages := slices.Clone(bases)

	if pattern*strength <= 0 {
		if orb <= 0 {
			return pages
		}
	}

	hues := []string{slotEdge}
	if orb > 0 {
		hues = orbHues(l.tokens["orbs-tint"])
	}

	if !hasBackdrop {
		backdrop = shadowNone
	}

	for _, name := range hues {
		color, painted := l.hue(name)
		if !painted {
			continue
		}

		label := backdrop
		if orb > 0 {
			label += ", " + name + " orb"
		}

		strongest := strongestPages(bases, layers{
			orb: withAlpha(color, float64(MaxOrb*orb)), hasOrb: orb > 0,
			line: withAlpha(edge, float64(pattern*strength)),
		})
		pages = append(pages, strongest...)
		l.check(strongest, "the page's backdrop at its strongest ("+label+")")
	}

	return pages
}

type layers struct {
	orb    RGBA
	hasOrb bool
	line   RGBA
}

func strongestPages(bases []RGBA, over layers) []RGBA {
	strongest := make([]RGBA, 0, len(bases))

	for _, base := range bases {
		lit := base
		if over.hasOrb {
			lit = Composite(over.orb, base)
		}

		strongest = append(strongest, Composite(over.line, lit))
	}

	return strongest
}

func (l *look) wallpaper(page RGBA) []RGBA {
	strength := l.amount("wallpaper-strength", 0)
	if strength <= 0 {
		return nil
	}

	hues := make([]RGBA, 0, len(wallpaperSlots()))
	present := make([]bool, 0, len(wallpaperSlots()))
	anyHue := false

	for _, name := range wallpaperSlots() {
		color, painted := RGBA{}, false
		if _, set := l.tokens[name]; set {
			color, painted = l.hue(name)
		}

		hues = append(hues, color)
		present = append(present, painted)
		anyHue = anyHue || painted
	}

	if !anyHue {
		return nil
	}

	points := wallpaperPoints()
	walled := make([]RGBA, 0, len(points))

	for _, point := range points {
		walled = append(walled, wallpaperAt(point, hues, present, strength, page))
	}

	l.check(walled, "the page's wallpaper at its strongest")

	return walled
}
