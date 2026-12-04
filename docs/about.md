---
title: "O projekcie ryczalt-cli i jego ograniczenia"
description: "Czego ryczalt-cli nie robi, jak ułożony jest kod i jak uruchomić testy, także sprawdzenie JPK_EWP przez xmllint. Licencja MIT, autor i repozytorium na Codeberg."
---

# O projekcie

## Czego narzędzie nie robi

- Obsługuje jeden przypadek: ryczałt od przychodów ewidencjonowanych, zwolnienie
  z VAT (art. 113) i zaliczki miesięczne. Inne ustawienia w `tax.form`,
  `tax.payment` i `tax.vat_status` program odrzuca przy wczytaniu konfiguracji.
- Zna jedną stawkę ryczałtu naraz, wpisaną w `tax.rate`.
- Niczego nie składa. PIT-28, plik JPK_EWP i DRA przygotowuje się z jego
  kwot, a składa samodzielnie przez oficjalne portale. Do KSeF wysyła tylko
  fakturę, przez ksef-cli.
- Nie wykonuje przelewów. `ryczalt paid` tylko zapisuje wpłatę.
- Nie tworzy pliku PDF z fakturą. Robi to Invoify, a `ryczalt new` przygotowuje
  dla niego `invoice.json`.
- `ryczalt new` działa tylko dla faktur w walucie obcej. Kopiuje poprzednią
  fakturę, więc pierwszą trzeba przygotować samodzielnie.
- Nie obsługuje faktur korygujących ani zaliczkowych. Taka faktura w archiwum
  przerywa pracę z błędem.
- Nie jest doradztwem podatkowym. Program nie rozstrzyga kwestii prawnych,
  np. wyboru `revenue_basis` albo stawki. Kwoty składek na dany rok trzeba
  aktualizować co roku, a każda wartość ma w programie podane źródło
  (`ryczalt rules`).

## Rozwój

Polecenia leżą w `cmd/ryczalt/`, po jednym pliku na polecenie, jako pakiet
`main`. Reszta jest w `internal/`. Kod korzysta wyłącznie z biblioteki
standardowej Go.

- `money`: kwoty w groszach z informacją, jak pewne są, zaokrąglanie i zapis w PLN.
- `calendar`: święta, dni robocze i przesuwanie terminu z dni wolnych.
- `finding`: ostrzeżenie lub uwaga o księgach jako wartość, bez drukowania.
- `rules`: liczby na dany rok z ich źródłami, stawki składek, stawki ryczałtu
  i progi składki zdrowotnej.
- `config`: wczytuje `ryczalt.conf` do jednej wartości.
- `archive`: foldery z fakturami na dysku wczytane do faktur, uwagi o nich
  i kolejny `invoice.json`.
- `payments`: rejestr wpłat: odczyt, dopisywanie, unieważnianie wierszy.
- `nbp`: kursy NBP z tabeli A, z pamięcią podręczną.
- `tax`: miesiące i lata policzone z faktur i wpłat oraz to, co z nich
  pokazują `status`, `year` i `forms`. Nie czyta ani nie zapisuje plików.
- `register`: ewidencja przychodów: jej wiersze, jako CSV i jako plik JPK_EWP(4).
- `archivetest`: budowanie archiwów faktur do testów.

Importy idą w jedną stronę: `money`, `calendar` i `finding` nie importują
żadnego z pozostałych; `rules`, `config`, `archive`, `payments` i `nbp`
korzystają tylko z tych trzech (`config` także z `rules`); `tax` korzysta ze
wszystkich tych pakietów, `register` z `tax`, a polecenia ze wszystkiego.

```bash
go test ./...
```

Test pliku JPK_EWP w `internal/register` sprawdza go oficjalnym schematem MF
z jego `testdata/` za pomocą `xmllint`. Bez `xmllint` ten fragment testu jest
pomijany.

## Licencja

Licencja MIT. Szczegóły w pliku [LICENSE](https://codeberg.org/piotrkrzysztof/ryczalt-cli/src/branch/main/LICENSE).

## Autor

Piotr Krzysztof Lis, [piotrkrzysztof.dev](https://piotrkrzysztof.dev). Kod źródłowy jest na [Codeberg](https://codeberg.org/piotrkrzysztof/ryczalt-cli), a jego kopia na [GitHubie](https://github.com/straightchlorine/ryczalt-cli).
