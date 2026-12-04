package tax

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/config"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/money"
	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/rules"
)

// FormYear is the tax year of PIT-28(28), the form the field numbers are taken from.
const FormYear = 2026

// FormField is one field of a form: its number, what it is for, the value to
// enter and a note on where the value comes from.
type FormField struct {
	No, Label, Value, Note string // the field number, its meaning, what to enter, where it comes from
}

// PIT28Form is what goes into PIT-28.
type PIT28Form struct {
	Name         string      // the form's name: PIT-28(28) for the year it is mapped for
	From, To     time.Time   // the days to file it between
	OtherYear    bool        // the year is not the one the field numbers are taken from
	RateUnmapped bool        // the field numbers are mapped for the 12% rate only
	Fields       []FormField // the part Q field, the ryczałt of each month, comes last
}

// DRAForm is block XII of the ZUS DRA for April, the health settlement.
type DRAForm struct {
	By          time.Time   // the day the settlement is due
	Insured     bool        // some month of the year was insured; without one nothing is settled
	Head        []FormField // the fields before the settlement
	WageMissing bool        // the year has no average wage figure: the settlement fields are n/a
	Settlement  []FormField // fields 23 to 29
}

// FormsView is what goes into PIT-28(28) and block XII of the ZUS DRA for
// April, field by field, from a year's figures.
type FormsView struct {
	Year       int       // the tax year
	Complete   bool      // the year is over and invoiced
	NoBusiness string    // what ryczalt year says of a year before the business started; "" otherwise
	Estimate   string    // which months the figures assume, and like which; "" when they are final
	PIT        PIT28Form // the fields of the PIT-28
	DRA        DRAForm   // block XII of the ZUS DRA
}

// ViewForms works out the form fields of the year s settles. With an
// estimate, the fields are those of the year as it is expected to end. It does
// not look at s.Unrated: with an invoice without an NBP rate the revenue is
// partial, so the caller must refuse first.
func ViewForms(c config.Config, s YearSheet, months []Month, est *YearEstimate) FormsView {
	v := FormsView{Year: s.Year}

	if c.BusinessStart.Year() > s.Year {
		v.NoBusiness = noBusinessText(c, s.Year)
	}

	if est != nil {
		v.Estimate = est.Assumption(s.Year)
		s, months = est.Sheet, est.Months
	}

	v.Complete = s.Complete

	pln := formMoney(est != nil)
	v.PIT = pit28Fields(c, s, months, pln)
	v.DRA = draFields(s, pln)

	return v
}

// formMoney is how a form shows a value in PLN: with ~ in front when the
// year is an estimate.
func formMoney(estimated bool) func(g int64) string {
	return func(g int64) string {
		v := money.OfficialText(g)
		if estimated {
			v = "~" + v
		}

		return v
	}
}

// pit28Fields are the fields of PIT-28 for the year s settles.
func pit28Fields(c config.Config, s YearSheet, months []Month, pln func(int64) string) PIT28Form {
	ends := YearEndDates(s.Year)
	f := PIT28Form{
		Name:         "PIT-28",
		From:         ends.PITFrom,
		To:           ends.PITTo,
		OtherYear:    s.Year != FormYear,
		RateUnmapped: c.Rate != "12",
	}

	if s.Year == FormYear {
		f.Name = "PIT-28(28)"
	}

	f.Fields = []FormField{
		{"P_4", "tax year", strconv.Itoa(s.Year), ""},
		{"P_30", "revenue, own business, 12%", pln(s.Revenue.Grosze), "part D, row 1"},
		{"P_57", "revenue together, 12%", pln(s.Revenue.Grosze), ""},
		{"P_63", "revenue together", pln(s.Revenue.Grosze), ""},

		{"P_98", "social contributions paid", pln(s.SocialPaid), fmt.Sprintf("paid in %d", s.Year)},
		{
			"P_105", "health contributions (art. 11 1a)", pln(s.HealthHalf),
			"50% of " + strings.TrimPrefix(pln(s.HealthPaid), "~") + " paid",
		},
		{"P_137", "revenue after deductions, 12%", pln(s.Revenue.Grosze - s.deductions), ""},

		{"P_202", "tax base, 12%", pln(s.Base), "whole PLN"},
		{"P_217", "ryczalt 12%", pln(s.Tax), ""},
		{"P_232", "ryczalt due", pln(s.Tax), "whole PLN"},
		{"P_236", "ryczalt paid", pln(s.Advances), "advances for the year's months"},
	}

	if s.Result >= 0 {
		f.Fields = append(f.Fields, FormField{"P_237", "ryczalt to pay", pln(s.Result), "by " + f.To.Format(time.DateOnly)})
	} else {
		f.Fields = append(f.Fields, FormField{"P_238", "overpayment", pln(-s.Result), "refunded after filing"})
	}

	f.Fields = append(f.Fields, FormField{
		"P_239-50", "ryczalt computed per month (Q)", "", monthlyRyczalt(s.Year, months),
	})

	return f
}

// monthlyRyczalt lists the ryczałt computed for each month of the year,
// paid or not: part Q of PIT-28.
func monthlyRyczalt(year int, months []Month) string {
	var q []string
	for mo := time.January; mo <= time.December; mo++ {
		start := time.Date(year, mo, 1, 0, 0, 0, 0, time.UTC)

		var g int64
		if i := slices.IndexFunc(months, func(m Month) bool { return m.Start.Equal(start) }); i >= 0 {
			g = months[i].Ryczalt.Grosze
		}

		q = append(q, fmt.Sprintf("%s %s", start.Format("Jan"), money.ShortText(money.Amount{Grosze: g, Status: money.Official})))
	}

	return strings.Join(q, ", ")
}

// forecastText wraps pln so that its values carry the ~ of a forecast, once.
func forecastText(pln func(int64) string) func(int64) string {
	return func(g int64) string {
		v := pln(g)
		if strings.HasPrefix(v, "~") {
			return v
		}

		return "~" + v
	}
}

// draFields are the fields of block XII of the ZUS DRA for April, the annual
// health settlement of the year s settles.
func draFields(s YearSheet, pln func(int64) string) DRAForm {
	f := DRAForm{By: YearEndDates(s.Year).HealthBy, Insured: s.Months > 0}
	if !f.Insured {
		return f
	}

	f.Head = []FormField{
		{"01", "settlement year", strconv.Itoa(s.Year), ""},
		{"21", "taxation form: ryczalt", "X", ""},
		{"22", "revenue", pln(s.HealthBase), "less social ZUS paid"},
	}

	if s.HealthYear.Status == money.Unknown {
		f.WageMissing = true
		f.Settlement = []FormField{
			{"23", "annual base", "n/a", ""},
			{"24", "annual contribution", "n/a", ""},
			{"25", "monthly contributions, sum", "n/a", ""},
			{"26/27", "to pay, or overpaid", "n/a", ""},
			{"28/29", "to pay or overpaid, together", "n/a", ""},
		}

		return f
	}

	if s.HealthYear.Status != money.Official {
		pln = forecastText(pln)
	}

	f.Settlement = []FormField{
		{
			"23", "annual base", pln(s.HealthYearBase.Grosze),
			fmt.Sprintf("%d x %s", s.Months, money.Text(rules.HealthBase(s.Year, s.Bracket))),
		},
		{"24", "annual contribution", pln(s.HealthYear.Grosze), "9% of field 23"},
		{"25", "monthly contributions, sum", pln(s.HealthMonthly), "as on the monthly DRAs"},
	}

	if s.HealthSettle >= 0 {
		f.Settlement = append(f.Settlement,
			FormField{"26", "to pay", pln(s.HealthSettle), ""},
			FormField{
				"28", "to pay, together", pln(s.HealthSettle),
				"also into block VI and IX.02; one transfer to your NRS account",
			},
		)

		return f
	}

	f.Settlement = append(f.Settlement,
		FormField{"27", "overpaid", pln(-s.HealthSettle), ""},
		FormField{"29", "overpaid, together", pln(-s.HealthSettle), "refund on request (RZS-R)"},
	)

	return f
}
