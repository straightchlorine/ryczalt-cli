package tax

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/money"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/payments"
)

// dueMonth is an invoiced month with known amounts due.
func dueMonth(t *testing.T, start, due string) Month {
	t.Helper()

	return Month{
		Start: day(t, start), Due: day(t, due), Invoiced: true,
		Social: money.Amount{Grosze: 40000, Status: money.Official}, Health: money.Amount{Grosze: 80000, Status: money.Official},
		FPFS: money.Amount{Grosze: 0, Status: money.Official}, Ryczalt: money.Amount{Grosze: 150000, Status: money.Official},
	}
}

func TestPlanPaid(t *testing.T) {
	today := day(t, "2026-11-25")
	oct := dueMonth(t, "2026-10-01", "2026-11-20")
	nov := dueMonth(t, "2026-11-01", "2026-12-21")
	unrated := dueMonth(t, "2026-09-01", "2026-10-20")
	unrated.Ryczalt = money.Amount{Status: money.Unknown}
	unrated.Invoiced = false
	unknownHealth := dueMonth(t, "2026-08-01", "2026-09-21")
	unknownHealth.Health = money.Amount{Status: money.Unknown}
	months := []Month{unknownHealth, unrated, oct, nov}

	row := func(on, period, kind string, g int64) payments.Payment {
		return payments.Payment{PaidOn: day(t, on), Period: day(t, period+"-01"), Kind: kind, Grosze: g}
	}
	req := func(first, last, kind string, override int64, on string, onDue bool) PaidRequest {
		return PaidRequest{First: day(t, first+"-01"), Last: day(t, last+"-01"), Kind: kind, Override: override, PaidOn: day(t, on), OnDue: onDue}
	}
	social := []payments.Payment{row("2026-11-20", "2026-10", "social", 40000)}
	health := []payments.Payment{row("2026-09-21", "2026-08", "health", 79000)}

	cases := []struct {
		name        string
		req         PaidRequest
		paid        []payments.Payment
		wantRows    []payments.Payment
		wantAlready []string
		errHas      string
	}{
		{
			name: "the default kinds, the zero fpfs left out",
			req:  req("2026-10", "2026-10", "", -1, "2026-11-24", false),
			wantRows: []payments.Payment{
				row("2026-11-24", "2026-10", "social", 40000),
				row("2026-11-24", "2026-10", "health", 80000),
				row("2026-11-24", "2026-10", "ryczalt", 150000),
			},
		},
		{
			name: "zus is the three ZUS kinds",
			req:  req("2026-10", "2026-10", "zus", -1, "2026-11-24", false),
			wantRows: []payments.Payment{
				row("2026-11-24", "2026-10", "social", 40000),
				row("2026-11-24", "2026-10", "health", 80000),
			},
		},
		{
			name: "what is recorded is left as it is",
			req:  req("2026-10", "2026-10", "", -1, "2026-11-24", false),
			paid: social,
			wantRows: []payments.Payment{
				row("2026-11-24", "2026-10", "health", 80000),
				row("2026-11-24", "2026-10", "ryczalt", 150000),
			},
			wantAlready: []string{"2026-10 social"},
		},
		{
			name:        "everything recorded gives no row",
			req:         req("2026-10", "2026-10", "social", -1, "2026-11-24", false),
			paid:        social,
			wantAlready: []string{"2026-10 social"},
		},
		{
			name:     "an amount is a further payment",
			req:      req("2026-10", "2026-10", "social", 1000, "2026-11-24", false),
			paid:     social,
			wantRows: []payments.Payment{row("2026-11-24", "2026-10", "social", 1000)},
		},
		{
			name: "each month on its own deadline",
			req:  req("2026-10", "2026-10", "ryczalt", -1, "2026-11-25", true),
			wantRows: []payments.Payment{
				row("2026-11-20", "2026-10", "ryczalt", 150000),
			},
		},
		{
			name: "no ryczalt for a month not invoiced, without a kind",
			req:  req("2026-09", "2026-09", "", -1, "2026-11-24", false),
			wantRows: []payments.Payment{
				row("2026-11-24", "2026-09", "social", 40000),
				row("2026-11-24", "2026-09", "health", 80000),
			},
		},
		{
			name:   "an amount not known, for a kind asked",
			req:    req("2026-09", "2026-09", "ryczalt", -1, "2026-11-24", false),
			errHas: "2026-09 ryczalt: the amount due is not known yet; record it with: ryczalt paid 2026-09 ryczalt AMOUNT",
		},
		{
			name:        "a recorded month stays as it is while its amount is unknown",
			req:         req("2026-08", "2026-08", "health", -1, "2026-11-24", false),
			paid:        health,
			wantAlready: []string{"2026-08 health"},
		},
		{
			name:   "a kind that does not exist",
			req:    req("2026-10", "2026-10", "vat", -1, "2026-11-24", false),
			errHas: `kind "vat" is not one of`,
		},
		{
			name:   "a deadline still ahead",
			req:    req("2026-11", "2026-11", "zus", -1, "2026-11-25", true),
			errHas: "2026-11: its deadline 2026-12-21 is still ahead",
		},
		{
			name:   "paid before the month began",
			req:    req("2026-11", "2026-11", "zus", -1, "2026-10-31", false),
			errHas: "2026-11: paid on 2026-10-31, before the month began",
		},
		{
			name:   "a month that is not there",
			req:    req("2026-12", "2026-12", "zus", -1, "2026-11-25", false),
			errHas: "2026-12 is not a month of business up to today",
		},
	}

	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			plan, err := PlanPaid(c.req, months, c.paid, today)
			if c.errHas != "" {
				if err == nil || !strings.Contains(err.Error(), c.errHas) {
					t.Fatalf("got %v, want an error with %q", err, c.errHas)
				}

				return
			}

			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(plan.Rows, c.wantRows) {
				t.Errorf("rows: got %+v, want %+v", plan.Rows, c.wantRows)
			}
			if !reflect.DeepEqual(plan.Already, c.wantAlready) {
				t.Errorf("already: got %v, want %v", plan.Already, c.wantAlready)
			}
		})
	}
}

func TestPaidPlanNothingToRecord(t *testing.T) {
	if err := (PaidPlan{Rows: []payments.Payment{{}}}).NothingToRecord(); err != nil {
		t.Errorf("a plan with a row: %v", err)
	}

	if err := (PaidPlan{}).NothingToRecord(); err == nil || err.Error() != "nothing to record" {
		t.Errorf("an empty plan: %v", err)
	}

	err := PaidPlan{Already: []string{"2026-10 social"}}.NothingToRecord()
	if err == nil || err.Error() != "nothing new to record; a further payment needs a KIND and an AMOUNT" {
		t.Errorf("a plan with everything recorded: %v", err)
	}
}

// An impossible payment date is a DateError, so a command can report it as a
// usage error. A month that is not there is a different error.
func TestPlanPaidDateError(t *testing.T) {
	today := day(t, "2026-11-25")
	months := []Month{dueMonth(t, "2026-11-01", "2026-12-21")}
	req := func(on string, onDue bool) PaidRequest {
		return PaidRequest{
			First: day(t, "2026-11-01"), Last: day(t, "2026-11-01"), Kind: "zus", Override: -1,
			PaidOn: day(t, on), OnDue: onDue,
		}
	}

	var bad DateError
	if _, err := PlanPaid(req("2026-11-25", true), months, nil, today); !errors.As(err, &bad) {
		t.Errorf("a deadline still ahead: %v", err)
	}

	if _, err := PlanPaid(req("2026-10-31", false), months, nil, today); !errors.As(err, &bad) {
		t.Errorf("paid before the month began: %v", err)
	}

	missing := req("2026-11-25", false)
	missing.First, missing.Last = day(t, "2026-12-01"), day(t, "2026-12-01")
	if _, err := PlanPaid(missing, months, nil, today); err == nil || errors.As(err, &bad) {
		t.Errorf("a month that is not there: %v", err)
	}
}

// A payment dated 2026-11-01 is not before November, so it is allowed.
func TestPlanPaidOnTheFirstDayOfTheMonth(t *testing.T) {
	today := day(t, "2026-11-25")
	months := []Month{dueMonth(t, "2026-11-01", "2026-12-21")}
	req := PaidRequest{
		First: day(t, "2026-11-01"), Last: day(t, "2026-11-01"), Kind: "zus", Override: -1,
		PaidOn: day(t, "2026-11-01"),
	}

	if _, err := PlanPaid(req, months, nil, today); err != nil {
		t.Errorf("paid on the first day of the month: %v", err)
	}
}
