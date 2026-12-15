package model

// MaterialPaymentRules determines which shortages Prima can cover. Its zero
// value allows all substitutions. The rules can be shared across games.
type MaterialPaymentRules struct {
	primaExcluded map[Material]struct{}
}

// NewMaterialPaymentRules blocks Prima substitution for the specified materials.
func NewMaterialPaymentRules(primaExcluded ...Material) MaterialPaymentRules {
	rules := MaterialPaymentRules{primaExcluded: make(map[Material]struct{}, len(primaExcluded))}
	for _, material := range primaExcluded {
		rules.primaExcluded[material] = struct{}{}
	}
	return rules
}

// CanPay reports whether cost can be paid with the available materials.
func (m Materials) CanPay(cost Materials, rules MaterialPaymentRules) bool {
	_, ok := m.primaAfterPayment(cost, rules)
	return ok
}

// Pay returns a new balance. Exact materials are spent before Prima, and a cost
// explicitly requiring Prima reserves that amount before covering any shortage.
func (m Materials) Pay(cost Materials, rules MaterialPaymentRules) (Materials, bool) {
	primaLeft, ok := m.primaAfterPayment(cost, rules)
	if !ok {
		return nil, false
	}
	remaining := m.Copy()
	for material, amount := range cost {
		if available := m[material]; material != PRIMA && amount > 0 && available > 0 {
			remaining[material] = max(0, available-amount)
		}
	}
	if m[PRIMA] > 0 {
		remaining[PRIMA] = primaLeft
	}
	return remaining, true
}

func (m Materials) primaAfterPayment(cost Materials, rules MaterialPaymentRules) (int, bool) {
	reserved := cost[PRIMA]
	prima := max(0, m[PRIMA])
	if reserved < 0 || reserved > prima {
		return 0, false
	}
	prima -= reserved
	for material, amount := range cost {
		if material == nil || amount < 0 {
			return 0, false
		}
		if material == PRIMA || amount == 0 {
			continue
		}
		shortage := amount - max(0, m[material])
		if shortage <= 0 {
			continue
		}
		if _, excluded := rules.primaExcluded[material]; excluded || shortage > prima {
			return 0, false
		}
		prima -= shortage
	}
	return prima, true
}
