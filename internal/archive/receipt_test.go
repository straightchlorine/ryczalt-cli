package archive

import (
	"slices"
	"testing"

	"codeberg.org/piotrkrzysztof/ryczalt-cli/internal/archivetest"
)

func TestReadUPO(t *testing.T) {
	got, err := readUPO([]byte(archivetest.UPO([2]string{" INV-1 ", " K-1 "}, [2]string{"", "K-2"})))
	if want := []receiptEntry{{"INV-1", "K-1", "Offline"}}; err != nil || !slices.Equal(got, want) {
		t.Errorf("got %v %v, want %v", got, err, want)
	}

	if _, err := readUPO([]byte("<Potwierdzenie>")); err == nil {
		t.Error("a UPO that is cut off is an error")
	}
}

func TestReadMeta(t *testing.T) {
	e, err := readMeta([]byte(`{"invoice_number":" INV-1 ","ksef_number":"K-1","aes_key_hex":"00"}`))
	if want := (receiptEntry{number: "INV-1", ksefNumber: "K-1"}); err != nil || e != want {
		t.Errorf("got %v %v, want %v", e, err, want)
	}

	if _, err := readMeta([]byte("not json")); err == nil {
		t.Error("a meta.json that is not JSON is an error")
	}
}
