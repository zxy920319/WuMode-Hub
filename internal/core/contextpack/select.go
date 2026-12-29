package contextpack

// Select charges whole groups, including separators. One large optional
// group cannot prevent a later small group from fitting.
func Select(blocks []Block, o Options) ([]Block, []string, error) {
	var groups [][]Block
	index := map[string]int{}
	for _, b := range blocks {
		key := "id/" + b.ID
		if b.Group != "" {
			key = "group/" + b.Group
		}
		i, ok := index[key]
		if !ok {
			i = len(groups)
			index[key] = i
			groups = append(groups, nil)
		}
		groups[i] = append(groups[i], b)
	}
	selected := []Block{}
	optional := [][]Block{}
	for _, g := range groups {
		required := false
		for _, b := range g {
			required = required || b.Required
		}
		if required {
			selected = append(selected, g...)
		} else {
			optional = append(optional, g)
		}
	}
	if len(selected) == 0 {
		return nil, nil, Fail("required_unavailable")
	}
	_, used := render(selected, o.Format)
	if used > o.Budget {
		e := Fail("budget_required")
		e.RequiredUnits = used
		e.PointerAvailable = o.Mode != "pointer"
		return nil, nil, e
	}
	omitted := []string{}
	for _, g := range optional {
		_, cost := render(g, o.Format)
		if o.Format == "json" {
			cost--
		} else {
			cost++
		}
		if used+cost > o.Budget {
			for _, b := range g {
				omitted = append(omitted, b.ID)
			}
			continue
		}
		used += cost
		selected = append(selected, g...)
	}
	return selected, omitted, nil
}
