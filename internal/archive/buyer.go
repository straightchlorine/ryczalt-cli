package archive

import (
	"cmp"
	"regexp"
	"strings"
)

var (
	nipNoise = regexp.MustCompile(`[\s-]`)
	isVatUE  = regexp.MustCompile(`^[A-Z]{2}[0-9A-Z+*]{1,12}$`)

	// the custom fields ksef-cli takes for the buyer's VAT number, in its order
	vatKeys = []string{"NrVatUE", "VAT UE", "VAT-UE", "VAT ID", "VAT"}
)

// euVATPrefixes are the country prefixes FA(3) takes for an EU VAT number.
const euVATPrefixes = "AT BE BG CY CZ DE DK EE EL ES FI FR HR HU IE IT LT LU LV MT NL PL " +
	"PT RO SE SI SK XI"

// countryNames are the country names Invoify's free-text field may hold.
var countryNames = map[string]string{
	"AUSTRIA": "AT", "BELGIUM": "BE", "BELGIA": "BE", "BULGARIA": "BG", "BUŁGARIA": "BG",
	"CROATIA": "HR", "CHORWACJA": "HR", "CYPRUS": "CY", "CYPR": "CY", "CZECHIA": "CZ",
	"CZECH REPUBLIC": "CZ", "CZECHY": "CZ", "DENMARK": "DK", "DANIA": "DK", "ESTONIA": "EE",
	"FINLAND": "FI", "FINLANDIA": "FI", "FRANCE": "FR", "FRANCJA": "FR", "GERMANY": "DE",
	"NIEMCY": "DE", "GREECE": "GR", "GRECJA": "GR", "HUNGARY": "HU", "WĘGRY": "HU",
	"IRELAND": "IE", "IRLANDIA": "IE", "ITALY": "IT", "WŁOCHY": "IT", "LATVIA": "LV",
	"ŁOTWA": "LV", "LITHUANIA": "LT", "LITWA": "LT", "LUXEMBOURG": "LU", "LUKSEMBURG": "LU",
	"MALTA": "MT", "NETHERLANDS": "NL", "HOLANDIA": "NL", "NIDERLANDY": "NL", "POLAND": "PL",
	"POLSKA": "PL", "PORTUGAL": "PT", "PORTUGALIA": "PT", "ROMANIA": "RO", "RUMUNIA": "RO",
	"SLOVAKIA": "SK", "SŁOWACJA": "SK", "SLOVENIA": "SI", "SŁOWENIA": "SI", "SPAIN": "ES",
	"HISZPANIA": "ES", "SWEDEN": "SE", "SZWECJA": "SE", "UNITED KINGDOM": "GB",
	"WIELKA BRYTANIA": "GB", "UNITED STATES": "US", "USA": "US", "STANY ZJEDNOCZONE": "US",
	"SWITZERLAND": "CH", "SZWAJCARIA": "CH", "NORWAY": "NO", "NORWEGIA": "NO",
	"UKRAINE": "UA", "UKRAINA": "UA",
}

// schemaCountries is the schema's TKodKraju, the codes a KodKraju may hold; it
// is copied from ksef-cli (internal/fa3/codes.go, countryCodes) and must stay
// the same. Greece is GR here, though its VAT prefix is EL.
const schemaCountries = "AF AX AL DZ AD AO AI AQ AG AN SA AR AM AW AU AT AZ BS BH BD BB " +
	"BE BZ BJ BM BT BY BO BQ BA BW BR BN IO BG BF BI XC CL CN HR CW " +
	"CY TD ME DK DM DO DJ EG EC ER EE ET FK FJ PH FI FR TF GA GM GH " +
	"GI GR GD GL GE GU GG GY GF GP GT GN GQ GW HT ES HN HK IN ID IQ " +
	"IR IE IS IL JM JP YE JE JO KY KH CM CA QA KZ KE KG KI CO KM CG " +
	"CD KP XK CR CU KW LA LS LB LR LY LI LT LV LU MK MG YT MO MW MV " +
	"MY ML MT MP MA MQ MR MU MX XL FM UM MD MC MN MS MZ MM NA NR NP " +
	"NL DE NE NG NI NU NF NO NC NZ PS OM PK PW PA PG PY PE PN PF PL " +
	"GS PT PR CF CZ KR ZA RE RU RO RW EH BL KN LC MF VC SV WS AS SM " +
	"SN RS SC SL SG SK SI SO LK PM US SZ SD SS SR SJ SH SY CH SE TJ " +
	"TH TW TZ TG TK TO TT TN TR TM TV UG UA UY UZ VU WF VA HU VE GB " +
	"VN IT TL CI BV CX IM SX CK VI VG HM CC MH FO SB ST TC ZM CV ZW " +
	"AE XI"

// schemaCountrySet is schemaCountries as a set.
var schemaCountrySet = fieldSet(schemaCountries)

// fieldSet is the set of the words of list.
func fieldSet(list string) map[string]bool {
	set := map[string]bool{}
	for _, w := range strings.Fields(list) {
		set[w] = true
	}

	return set
}

// countryCode is the 2-letter code for a code or a known country name, else "".
func countryCode(s string) string {
	s = strings.ToUpper(strings.TrimSpace(s))
	if code, ok := countryNames[s]; ok {
		return code
	}

	if s == "EL" {
		return "GR" // EL is the VAT prefix of Greece, not its country code
	}

	if schemaCountrySet[s] {
		return s
	}

	return ""
}

// customField returns the value of the first custom field whose key matches
// one of keys, tried in order. An empty value is still found, so it hides the
// later keys, as in ksef-cli.
func customField(fields []customInput, keys ...string) string {
	for _, key := range keys {
		for _, f := range fields {
			if strings.EqualFold(strings.TrimSpace(f.Key), key) {
				return strings.TrimSpace(f.Value)
			}
		}
	}

	return ""
}

// setBuyer fills the buyer's id fields from the receiver's country and custom
// fields, by the rules ksef-cli uses to write the FA(3). A NIP or an EU VAT
// number becomes a VAT id, another id keeps its country, and a buyer with no id
// keeps only its country. A VAT field that is not a VAT number goes to badVAT.
func (inv *Invoice) setBuyer(country string, fields []customInput) {
	nip := strings.TrimPrefix(strings.ToUpper(nipNoise.ReplaceAllString(customField(fields, "NIP"), "")), "PL")
	vat := strings.ToUpper(strings.ReplaceAll(customField(fields, vatKeys...), " ", ""))
	other := customField(fields, "NrID")
	code := countryCode(cmp.Or(customField(fields, "KodKraju"), country))

	// ksef-cli writes Greece's VAT prefix EL, whichever way it is typed
	if strings.HasPrefix(vat, "GR") {
		vat = "EL" + vat[2:]
	}

	switch {
	case !isVatUE.MatchString(vat): // no VAT field, or one ksef-cli refuses to convert; badVAT keeps it as typed
		inv.badVAT, vat = vat, ""
	case strings.HasPrefix(vat, "PL"):
		nip = cmp.Or(nip, vat[2:])
		vat = ""
	case !strings.Contains(euVATPrefixes, vat[:2]):
		other = cmp.Or(other, vat)
		code = cmp.Or(code, vat[:2])
		vat = ""
	}

	switch {
	case nip != "":
		inv.BuyerCode, inv.BuyerID, inv.BuyerVAT = "PL", nip, true
	case vat != "":
		inv.BuyerCode, inv.BuyerID, inv.BuyerVAT = vatToISO(vat[:2]), vat[2:], true
	case other != "":
		inv.BuyerCode, inv.BuyerID = code, other
	default:
		inv.noBuyerID = code
	}
}

// vatToISO turns an EU VAT prefix into the ISO country code: Greece is EL
// in VAT numbers and GR elsewhere.
func vatToISO(code string) string {
	if code = strings.ToUpper(code); code == "EL" {
		return "GR"
	}
	return code
}

// euVAT are the EU member states other than Poland, by ISO code. A business
// in one carries a VAT number. It is euVATPrefixes without PL, whose numbers
// are read as a NIP, and XI, Northern Ireland, which is not a state; Greece is
// GR here and EL in the prefixes.
var euVAT = euStates()

// euStates builds euVAT from euVATPrefixes.
func euStates() map[string]bool {
	states := fieldSet(euVATPrefixes)
	delete(states, "PL")
	delete(states, "XI")
	delete(states, "EL")
	states["GR"] = true

	return states
}

// faBuyer is the identification of the buyer as an FA(3) writes it.
type faBuyer struct {
	NIP, KodUE, NrVatUE, KodKraju, NrID, BrakID string
}

// setBuyerFA fills the buyer's id fields from the decoded buyer of an FA(3) and
// the country of the buyer's address, which a buyer with no id keeps.
func setBuyerFA(inv *Invoice, b faBuyer, country string) {
	nip, nrVatUE, nrID := strings.TrimSpace(b.NIP), strings.TrimSpace(b.NrVatUE), strings.TrimSpace(b.NrID)
	kodUE, kodKraju, brakID := strings.TrimSpace(b.KodUE), strings.TrimSpace(b.KodKraju), strings.TrimSpace(b.BrakID)

	switch {
	case nip != "":
		inv.BuyerCode, inv.BuyerID, inv.BuyerVAT = "PL", nip, true
	case nrVatUE != "":
		inv.BuyerCode, inv.BuyerID, inv.BuyerVAT = vatToISO(kodUE), nrVatUE, true
	case nrID != "":
		inv.BuyerCode, inv.BuyerID = kodKraju, nrID
	case brakID != "":
		inv.noBuyerID = strings.ToUpper(strings.TrimSpace(country))
	}
}
