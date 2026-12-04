package tax

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/money"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/payments"
)

// DateError is the error of a payment date that cannot be right: one still
// ahead, or before the month it is for. It blames the caller's input, not the
// books.
type DateError struct{ Text string }

// Error is the text of the error.
func (e DateError) Error() string { return e.Text }

// PaidRequest is what the arguments of ryczalt paid ask for: the months from
// First to Last, for one kind or for the default ones, at the amounts due or
// at Override, paid on PaidOn or on each month's deadline.
type PaidRequest struct {
	First, Last time.Time
	Kind        string // "" for the default kinds, zus for the three ZUS kinds, else one of payments.Kinds
	Override    int64  // grosze, or -1 for the amounts due
	PaidOn      time.Time
	OnDue       bool
}

// PaidPlan is what a paid run decides to record: the rows, without ids, and
// the months and kinds already recorded.
type PaidPlan struct {
	Rows    []payments.Payment
	Already []string // "2026-10 social", left as they are
}

// NothingToRecord is the error of a plan that has no row.
func (p PaidPlan) NothingToRecord() error {
	if len(p.Rows) > 0 {
		return nil
	}

	if len(p.Already) > 0 {
		return errors.New("nothing new to record; a further payment needs a KIND and an AMOUNT")
	}

	return errors.New("nothing to record")
}

// PlanPaid decides which rows a paid run records for the months of req, from
// the months as computed and the payments already in the ledger. It writes
// and prints nothing. req.First and req.Last are first days of months at 00:00
// UTC, First not after Last. req.Override is -1 for the amount due, or the
// amount in grosze.
func PlanPaid(req PaidRequest, months []Month, ps []payments.Payment, today time.Time) (PaidPlan, error) {
	if req.Kind != "" {
		if err := payments.CheckKind(req.Kind, "zus"); err != nil {
			return PaidPlan{}, err
		}
	}

	var plan PaidPlan

	for p := req.First; !p.After(req.Last); p = p.AddDate(0, 1, 0) {
		i := slices.IndexFunc(months, func(m Month) bool { return m.Start.Equal(p) })
		if i < 0 {
			return PaidPlan{}, fmt.Errorf("%s is not a month of business up to today", p.Format("2006-01"))
		}
		mo := months[i]

		on := req.PaidOn
		if req.OnDue {
			on = mo.Due
		}

		if on.After(today) {
			return PaidPlan{}, DateError{fmt.Sprintf("%s: its deadline %s is still ahead; "+
				"--on-due records what was paid, use --on with the day you paid", p.Format("2006-01"), on.Format(time.DateOnly))}
		}

		if on.Before(p) {
			return PaidPlan{}, DateError{fmt.Sprintf("%s: paid on %s, before the month began", p.Format("2006-01"), on.Format(time.DateOnly))}
		}

		due := map[string]money.Amount{"social": mo.Social, "health": mo.Health, "fpfs": mo.FPFS, "ryczalt": mo.Ryczalt}
		kinds := []string{req.Kind}
		switch req.Kind {
		case "":
			kinds = payments.Kinds
		case "zus":
			kinds = []string{"social", "health", "fpfs"}
		}

		for _, k := range kinds {
			_, _, recorded := payments.PaidFor(ps, p, k)
			recorded = recorded && req.Override < 0

			g := req.Override
			if g < 0 {
				if due[k].Status == money.Unknown && !recorded {
					if req.Kind == "" && k == "ryczalt" && !mo.Invoiced {
						continue // a month not yet invoiced has ZUS only
					}

					return PaidPlan{}, fmt.Errorf("%s %s: the amount due is not known yet; record it with: ryczalt paid %s %s AMOUNT",
						p.Format("2006-01"), k, p.Format("2006-01"), k)
				}

				g = due[k].Grosze
			}

			if g == 0 && due[k].Status != money.Unknown {
				continue // e.g. FP/FS outside the full phase
			}

			if recorded {
				plan.Already = append(plan.Already, p.Format("2006-01")+" "+k)
				continue
			}

			plan.Rows = append(plan.Rows, payments.Payment{PaidOn: on, Period: p, Kind: k, Grosze: g})
		}
	}

	return plan, nil
}
