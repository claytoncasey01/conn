package theme

func SlotProblem(slot, value string) string {
	spec, ok := newValidator().slots[slot]
	if !ok {
		return "unknown token " + show(slot)
	}

	return valueProblem(spec, CSSTrim(value))
}
