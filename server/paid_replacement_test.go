package main

import "testing"

// Group ids from freeGroupController follow argument order (1-based).
func fallbackFixture() (*Controller, uint64, uint64, uint64) {
	controller := freeGroupController(
		&UserGroup{Name: "Free", SystemAccess: "[1,2]", Delay: 30, ReplacedByPaid: true, IsPublicRegistration: true},
		&UserGroup{Name: "Bundle Pike KY", SystemAccess: "[2]", BillingEnabled: true, BillingMode: "all_users"},
		&UserGroup{Name: "VIP", SystemAccess: "[3]"},
	)
	return controller, 1, 2, 3
}

func TestFallbackRemovedWhenPaidHeld(t *testing.T) {
	c, free, paid, _ := fallbackFixture()
	u := &User{}
	u.SetGroupIds([]uint64{free, paid})
	if !applyFallbackGroups(u, c.UserGroups.GetAll(), c.UserGroups.Get) {
		t.Fatal("expected a change")
	}
	if u.IsMemberOf(free) {
		t.Fatal("free tier should be removed while a paid tier is held")
	}
	if !u.IsMemberOf(paid) || u.UserGroupId != paid {
		t.Fatalf("paid tier should remain and become primary, got primary=%d groups=%v", u.UserGroupId, u.GroupIds())
	}
}

func TestFallbackRestoredWhenNoPaid(t *testing.T) {
	c, free, _, vip := fallbackFixture()
	u := &User{}
	u.SetGroupIds([]uint64{vip})
	applyFallbackGroups(u, c.UserGroups.GetAll(), c.UserGroups.Get)
	if !u.IsMemberOf(free) || !u.IsMemberOf(vip) {
		t.Fatalf("free tier should be restored alongside other free groups, got %v", u.GroupIds())
	}
	// Restoring an empty membership set makes the fallback the primary.
	e := &User{}
	applyFallbackGroups(e, c.UserGroups.GetAll(), c.UserGroups.Get)
	if e.UserGroupId != free {
		t.Fatalf("empty user should land in the fallback tier, got primary=%d", e.UserGroupId)
	}
}

func TestFallbackNoopWithoutFlaggedGroups(t *testing.T) {
	c := freeGroupController(
		&UserGroup{Name: "Free", SystemAccess: "[1]"},
		&UserGroup{Name: "Paid", SystemAccess: "[2]", BillingEnabled: true, BillingMode: "all_users"},
	)
	u := &User{}
	u.SetGroupIds([]uint64{1, 2})
	if applyFallbackGroups(u, c.UserGroups.GetAll(), c.UserGroups.Get) {
		t.Fatal("no flagged groups means no change")
	}
	if !u.IsMemberOf(1) || !u.IsMemberOf(2) {
		t.Fatalf("memberships must be untouched, got %v", u.GroupIds())
	}
}

func TestFallbackFlagIgnoredOnBillingGroups(t *testing.T) {
	c := freeGroupController(
		&UserGroup{Name: "Paid A", SystemAccess: "[1]", BillingEnabled: true, BillingMode: "all_users", ReplacedByPaid: true},
		&UserGroup{Name: "Paid B", SystemAccess: "[2]", BillingEnabled: true, BillingMode: "all_users"},
	)
	u := &User{}
	u.SetGroupIds([]uint64{1, 2})
	applyFallbackGroups(u, c.UserGroups.GetAll(), c.UserGroups.Get)
	if !u.IsMemberOf(1) {
		t.Fatal("a paid tier must never be removed as a fallback")
	}
}

// A live paid tier must win over a delayed free tier on a shared system.
func TestLivePaidTierBeatsDelayedFreeTier(t *testing.T) {
	c, free, paid, _ := fallbackFixture()
	u := &User{}
	u.SetGroupIds([]uint64{free, paid})
	if got := c.userEffectiveDelay(u, testCall(2, 10), 0); got != 0 {
		t.Fatalf("system 2 is live via the paid tier, got delay %d", got)
	}
	if got := c.userEffectiveDelay(u, testCall(1, 10), 0); got != 30 {
		t.Fatalf("system 1 is only in the delayed free tier, got delay %d", got)
	}
}

func TestDelayFallsBackToUserWhenNoGroupConfigures(t *testing.T) {
	c := freeGroupController(&UserGroup{Name: "Plain", SystemAccess: "[1]"})
	u := &User{Delay: 5}
	u.SetGroupIds([]uint64{1})
	if got := c.userEffectiveDelay(u, testCall(1, 10), 0); got != 5 {
		t.Fatalf("user-level delay should apply when no group configures one, got %d", got)
	}
}

func TestFallbackRestoreClearsPinExpiry(t *testing.T) {
	c, free, paid, _ := fallbackFixture()
	// Canceled subscriber: paid tier already dropped, PIN expired by the webhook.
	u := &User{PinExpiresAt: 1}
	applyFallbackGroups(u, c.UserGroups.GetAll(), c.UserGroups.Get)
	if !u.IsMemberOf(free) || u.PinExpired() {
		t.Fatalf("restored free user must not be PIN-expired, got groups=%v pinExpiresAt=%d", u.GroupIds(), u.PinExpiresAt)
	}
	// A paid subscriber keeps whatever expiry billing set.
	p := &User{PinExpiresAt: 4102444800}
	p.SetGroupIds([]uint64{paid})
	applyFallbackGroups(p, c.UserGroups.GetAll(), c.UserGroups.Get)
	if p.PinExpiresAt != 4102444800 {
		t.Fatalf("paid user's PIN expiry must be untouched, got %d", p.PinExpiresAt)
	}
}
