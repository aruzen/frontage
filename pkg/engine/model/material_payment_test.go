package model

import (
	"reflect"
	"testing"
)

func TestPrimaPaysOnlyShortfallsAndReservesExplicitCost(t *testing.T) {
	balance := Materials{PYRO: 2, PRIMA: 4, FAITH: 1}
	cost := Materials{PYRO: 3, HYDRO: 1, PRIMA: 1}
	remaining, ok := balance.Pay(cost, MaterialPaymentRules{})
	if !ok || !reflect.DeepEqual(remaining, Materials{PYRO: 0, PRIMA: 1, FAITH: 1}) {
		t.Fatalf("payment returned %v, %v", remaining, ok)
	}
	if balance[PYRO] != 2 || balance[PRIMA] != 4 {
		t.Fatal("payment changed the original balance")
	}

	for _, material := range EnumerateMaterial() {
		if !balance.CanPay(Materials{material: 3}, MaterialPaymentRules{}) {
			t.Errorf("Prima could not cover %s", material.Name())
		}
	}
	if balance.CanPay(Materials{HYDRO: 2, AERO: 2, PRIMA: 1}, MaterialPaymentRules{}) {
		t.Fatal("explicit Prima requirement did not reserve that amount")
	}
	if (Materials{PYRO: 5}).CanPay(Materials{PRIMA: 1}, MaterialPaymentRules{}) {
		t.Fatal("other materials substituted for an explicit Prima cost")
	}
}

func TestPrimaExclusionStillAllowsExactPayment(t *testing.T) {
	balance := Materials{FAITH: 1, PRIMA: 3}
	rules := NewMaterialPaymentRules(FAITH)
	if balance.CanPay(Materials{FAITH: 2}, rules) {
		t.Fatal("Prima covered an excluded material")
	}
	remaining, ok := balance.Pay(Materials{FAITH: 1, PYRO: 2}, rules)
	if !ok || remaining[FAITH] != 0 || remaining[PRIMA] != 1 {
		t.Fatalf("mixed payment returned %v, %v", remaining, ok)
	}
	if remaining, ok := balance.Pay(Materials{FAITH: 2, PYRO: 1}, rules); ok || remaining != nil || balance[PRIMA] != 3 {
		t.Fatal("failed payment spent part of the balance")
	}
}
