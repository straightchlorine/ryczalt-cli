---
title: "Polecenia init, new, send, paid, year i inne"
description: "Polecenia ryczalt: init, new, add, send, sync, status, paid, void, year, ewid, forms, check, rules. Co wypisują, kiedy odmawiają, kody wyjścia i kolory."
---

# Polecenia

Polecenia z `[-c CONFIG]` czytają plik konfiguracyjny. Bez `-c` jest to plik z `$RYCZALT_CONFIG`, a gdy zmiennej brak, `$XDG_CONFIG_HOME/ryczalt.conf` (domyślnie `~/.config/ryczalt.conf`). Gdy nie zna się katalogu domowego, a nie ma też `-c`, `RYCZALT_CONFIG` ani `XDG_CONFIG_HOME`, polecenie kończy się kodem 2, zamiast szukać pliku w bieżącym folderze. Klucze opisuje [Konfiguracja](configuration.md), układ folderów [Archiwum faktur](archive.md).

Przykłady pochodzą z archiwum ze zmyślonymi danymi: sprzedawca Jan Kowalski (NIP 1234563218), nabywca Beispiel GmbH z Bawarii, jedna faktura na 4000.00 EUR miesięcznie, ryczałt 12%. W przykładach jest 25 listopada 2026. W każdym poleceniu „dzisiaj” to data w Polsce (Europe/Warsaw), niezależnie od strefy czasowej komputera. Ścieżki w wynikach skrócono do `/home/jan`.

`ryczalt -h` albo samo `ryczalt` wypisuje listę poleceń.

## `ryczalt init [-c CONFIG] [ARCHIVE]`

Tworzy plik konfiguracyjny z uprawnieniami tylko dla właściciela. Nie nadpisuje istniejącego pliku. Zapisuje go w miejscu z `-c`, a bez `-c` w miejscu, które podaje lista powyżej.

`ARCHIVE` to folder z folderami faktur `RRRR-MM`. Domyślnie `~/invoices`. Musi być ścieżką bezwzględną albo zaczynać się od `~/`. Ścieżka z jednoczesnym `'` i `"` jest odrzucana, bo konfiguracja nie ma jak jej zapisać. Odrzucana jest też ścieżka ze znakiem sterującym (na przykład tabulatorem albo końcem wiersza): polecenie kończy się kodem 2 i niczego nie zapisuje.

NIP trafia do pliku, jeśli ksef-cli jest zainstalowany (`ksef` z `PATH`) i polecenie `ksef config` podaje poprawny `nip=`. Gdy tak jest, `init` pisze, z którego pliku ksef-cli go wziął. Pola, których `init` nie zna (`tax.business_start`, `tax.revenue_basis`, `zus.chorobowa`, `client.calendar`), zostają puste, a `tax.rate` i `client.payment_days` dostają wartości `12` i `7`. Polecenia odmawiają pracy, dopóki nie wypełnisz wymaganych kluczy.

Wynik `ryczalt init ~/invoices` bez ksef-cli:

```
[  OK  ] wrote /home/jan/.config/ryczalt.conf
  fill in, then run ryczalt status:
  - tax.nip
  - tax.business_start
  - tax.revenue_basis
  - zus.chorobowa
  - client.calendar
  - zus.ulga_until and zus.preferential_until, if you had them
```

Gdy NIP pochodzi z ksef-cli, po pierwszej linii jest jeszcze:

```
[ INFO ] nip taken from ksef-cli's /home/jan/.config/ksef.conf
```

a `tax.nip` znika z listy do wypełnienia.

Drugie wywołanie na tym samym pliku:

```
Error: /home/jan/.config/ryczalt.conf already exists, leaving it alone
```

## `ryczalt new [-c CONFIG] [--date DATE] [--number NUMBER] [MONTH]`

Przygotowuje fakturę za miesiąc pracy jako plik `invoice.json` dla [Invoify](https://github.com/al1abb/invoify). Plik trafia do folderu miesiąca wystawienia (zwykle następnego po miesiącu pracy) i jest kopią poprzedniej faktury z `invoice.json`. Dalej importujesz go w Invoify, sprawdzasz i eksportujesz PDF.

`MONTH` to miesiąc pracy, na przykład `2026-10`. Domyślnie poprzedni miesiąc.

- `--date DATE` - data wystawienia. Domyślnie pierwszy dzień następnego miesiąca albo dzisiaj, jeśli to później.
- `--number NUMBER` - numer faktury. Domyślnie numer poprzedniej faktury, w którym `RRRR-MM` miesiąca jej wystawienia zastąpiono miesiącem wystawienia nowej.

Z poprzedniej faktury `new` zmienia numer, datę wystawienia, termin płatności, zdanie o kursie NBP z kwotą w PLN w opisie pierwszej pozycji i zdanie o okresie usługi w warunkach płatności. Resztę kopiuje bez zmian. Gdy któregoś z tych zdań brakuje, wypisuje ostrzeżenie. Zdanie o okresie usługi ma postać `from DD Month YYYY to DD Month YYYY` (np. `from 01 November 2026 to 30 November 2026`). Szkic Invoify nie ma pola na datę usługi, więc inne polecenia biorą koniec pracy z miesiąca daty „do” tego zdania (tylko gdy jest to miesiąc wystawienia albo jeden z trzech poprzednich), a w pozostałych przypadkach z ostatniego dnia miesiąca przed datą wystawienia. Termin płatności to data wystawienia plus `client.payment_days`, przesunięta według `client.calendar`.

Wynik `ryczalt new` w dniu 2026-11-25:

```
[  OK  ] wrote /home/jan/invoices/2026-11/invoice.json
         invoice   FV-2026-11-001, issued Wed 2026-11-25, due Wed 2026-12-02
         work      2026-10-01 to 2026-10-31
         rate      4.3955 PLN per EUR, NBP table 212/A/NBP/2026 of 2026-10-30
         revenue   4000.00 EUR = 17 582.00 PLN
         to pay    by Fri 2026-11-20: ryczalt 2 110*, zus 2 757.34, total 4 867.34 PLN
[ INFO ] copied from 2026-10/invoice.json; review the notes in Invoify before exporting
```

Odmawia, gdy:

- data wystawienia wypada przed końcem miesiąca pracy,
- nowy szkic zostałby przez resztę poleceń policzony jako praca za inny miesiąc: jest wystawiony później niż trzy miesiące po pracy (np. `--date 2027-02-02 2026-10`) albo faktura, z której `new` kopiuje, nie ma zdania o okresie usługi, a szkic jest wystawiony w innym miesiącu niż następny po pracy. Wtedy nic nie zapisuje. Wystaw fakturę w ciągu trzech miesięcy od pracy i zostaw zdanie w warunkach płatności,
- archiwum nie da się przeczytać (np. dwa pliki o tym samym numerze różnią się), bo nie sprawdzi wtedy, czy numer jest wolny,
- faktura o tym numerze już jest w archiwum,
- nie da się wyprowadzić numeru z poprzedniej faktury (podaj `--number`),
- nie ma wcześniejszego `invoice.json`, z którego można zacząć,
- poprzednia faktura jest w PLN (`new` zna na razie tylko faktury w walucie obcej),
- `invoice.json` w folderze docelowym już istnieje,
- kurs NBP nie jest jeszcze opublikowany.

Szkic, który zostałby policzony za inny miesiąc, `ryczalt new --date 2027-02-02 2026-10` odrzuca tak:

```
Error: a draft issued on 2027-02-02 would count as work for 2027-01, not 2026-10: the work is read from the period sentence in the payment terms, and only when the invoice is issued within 3 months of the work; issue it within 3 months of the work, and keep the sentence "from DD Month YYYY to DD Month YYYY" in the template's payment terms
```

`ryczalt new` po raz drugi:

```
Error: invoice FV-2026-11-001 already exists (2026-11/invoice.json); give another --number
```

## `ryczalt add [-c CONFIG] [--month YYYY-MM] [--move|-m] [--yes|-y] FILE...`

Wkłada dokumenty (PDF faktury z Invoify, umowę, potwierdzenie) do folderu miesiąca. Domyślnie do folderu najnowszej faktury. `--move` albo `-m` usuwa oryginały po skopiowaniu.

`--move` usuwa, więc najpierw pyta: `move 2 files into 2026-11, deleting the originals? [y/N]`. Pytanie idzie na stderr, a domyślna odpowiedź to nie. `--yes` albo `-y` odpowiada tak. Bez terminala (albo ze stdin z `/dev/null`, jak daje cron) polecenie odmawia z kodem wyjścia 2 i niczego nie przenosi. Gdy odpowiesz nie, nic nie kopiuje, wypisuje `[ INFO ] nothing moved; without --move the files are copied` i kończy się kodem 0. Jeśli przenoszenie przerwie się w połowie, pliki, które już przeniosło, są wypisane najpierw, każdy jako `moved`, a potem błąd wskazuje plik, który zawiódł.

Kopiowanie zachowuje czas modyfikacji i sprawdza rozmiar. Folder miesiąca powstaje, jeśli go nie ma.

Wynik `ryczalt add --month 2026-11 contract.pdf`:

```
[  OK  ] copied /home/jan/invoices/2026-11/contract.pdf
```

Z `--move` linia mówi `moved` zamiast `copied`:

```
[  OK  ] moved /home/jan/invoices/2026-11/contract.pdf
```

Odmawia, gdy:

- nie podano plików,
- plik nie jest zwykłym plikiem,
- plik o tej nazwie już leży w folderze miesiąca. Nic nie nadpisuje, a sprawdza wszystkie pliki, zanim skopiuje pierwszy,
- dwa podane pliki mają tę samą nazwę (`a/x.pdf` i `b/x.pdf`), więc drugi nie mógłby trafić do folderu. Nic się wtedy nie kopiuje ani nie przenosi,
- w archiwum nie ma faktury, a nie podano `--month`,
- `--month` nie wygląda jak `2026-12`,
- z `--move` nie ma terminala do zapytania i nie podano `--yes` (kod wyjścia 2).

To samo polecenie po raz drugi:

```
Error: /home/jan/invoices/2026-11/contract.pdf already exists, leaving it alone
```

Dwa pliki o tej samej nazwie:

```
Error: a/x.pdf and b/x.pdf have the same name; add them one at a time
```

## `ryczalt send [-c CONFIG] [--yes|-y] [MONTH]`

Wysyła fakturę do KSeF przez [ksef-cli](https://codeberg.org/piotrkrzysztof/ksef-cli). Potrzebuje ksef-cli nowszego niż 0.8.0: starszy nie ma polecenia `ksef config`, więc `init` nie bierze z niego NIP-u, a `send` odmawia przed uruchomieniem ksef-cli. Gdy `ksef config` kończy się błędem, `send` pokazuje, co wypisało, i mówi, że `send` potrzebuje ksef-cli nowszego niż 0.8.0. Powód: starszy ksef-cli kończy z kodem 0 bez UPO także wtedy, gdy KSeF przyjął fakturę, ale nie udało się zapisać UPO, a `send` wziąłby to za odmowę przy pytaniu. Wywołuje `ksef convert --send --sale-date DATA invoice.json ksef-NUMER.xml`, gdzie `DATA` to ostatni dzień pracy. FA(3) zapisuje się obok jako `ksef-NUMER.xml`, a UPO jako `ksef-NUMER.upo.xml`. Przed wysłaniem pyta ksef-cli.

Przy fakturze w walucie obcej `send` przekazuje ksef-cli kurs NBP, po którym liczy przychód (`--rate KURS`), i wypisuje go na stderr. Dzięki temu FA(3) ma ten sam kurs co opis faktury i ewidencja przychodów. Faktura w PLN nie dostaje `--rate`.

Wysyła ten jedyny `invoice.json` bez numeru KSeF, wystawiony od 1 kwietnia 2026. `MONTH` wskazuje miesiąc pracy, gdy czeka kilka faktur. Program ksef-cli to `ksef` z `PATH` albo `bin=` z sekcji `[ksef]`. Klucz `config=` trafia do niego jako `KSEF_CONFIG`.

Ustawienia ksef-cli `send` czyta poleceniem `ksef config`. Ostrzega na stderr, gdy:

- ksef-cli ma ustawione `env` inne niż `prod`,
- ksef-cli ma niepuste `convert_options`: te opcje obowiązują też przy tej fakturze, a ostrzeżenie je wymienia.

`send` zatrzymuje się, zanim cokolwiek zapisze, gdy:

- nie znajduje ksef-cli,
- `ksef config` kończy się błędem: `send` mówi, co wypisało, i dopiero wtedy dodaje, że `send` potrzebuje ksef-cli nowszego niż 0.8.0,
- `ksef config` nie odpowiada w ciągu 10 sekund (`ksef config did not answer in 10s`),
- `ksef config` nie wypisuje linii `env=` (`ksef config printed no env=; refusing to send`). Środowisko to jedyne, co `send` musi znać, zanim pozwoli ksef-cli iść dalej.

O fakturze wystawionej przed dzisiejszym dniem ostrzega ksef-cli, a `ryczalt new --date` przygotowuje szkic z dzisiejszą datą.

Po zakończeniu ksef-cli:

- kod 0 i UPO obok faktury: wysłana. Gdy w `[r2]` jest `bucket`, działa `ryczalt sync` (bez `--delete`), chyba że w archiwum leży klucz sesji KSeF zapisany jawnym tekstem w `.ksef/meta.json`. Wtedy wysyłka do R2 jest pominięta z ostrzeżeniem, a sama wysyłka do KSeF pozostaje udana. Gdy sama kopia do R2 się nie uda, `send` kończy z kodem 1 i mówi najpierw, że faktura została wysłana, a UPO zapisane, i że zawiodła tylko kopia: powtórzy ją `ryczalt sync`. Przypadek klucza sesji:

  ```
  [ WARN ] not uploading to R2: 2026-09/.ksef/meta.json: KSeF session key in clear text; delete aes_key_hex and aes_iv_hex
  ```
- kod 0 bez UPO: odmówiłeś przy pytaniu, nic nie poszło, `send` kończy się bez błędu. `ksef-NUMER.xml`, który ksef-cli zdążył zapisać, został: obok szkicu, który dostałby potem inny numer albo trafił do innego folderu miesiąca, liczyłby się jako druga wystawiona faktura i przychód byłby policzony dwa razy. Dlatego `send` pyta `remove the prepared ksef-NUMER.xml? [y/N]` (na stderr, domyślnie nie). `--yes` albo `-y` odpowiada tak; ksef-cli i tak zadaje własne pytanie o wysłanie. Przy tak usuwa plik i informuje o tym w linii `[ INFO ]`; podpowiedź ksef-cli, żeby wysłać ten plik poleceniem `ksef send`, wtedy nie dotyczy. Przy nie, a także bez terminala (albo ze stdin z `/dev/null`, jak daje cron), zostawia plik i mówi o tym w linii `[ INFO ]`. `ryczalt check` ostrzega o tym pliku, dopóki go nie usuniesz. O plik, który już był przed tym uruchomieniem, nie pyta i zostaje. Kolejne `ryczalt send` proponuje fakturę od nowa, z aktualnego `invoice.json`.
- kod 0, ale `send` nie może sprawdzić, czy jest UPO, z innego powodu niż to, że go nie ma (na przykład folder, którego nie wolno czytać): kończy się tym błędem i zostawia XML.
- inny kod: wysyłka się nie udała albo jej wynik jest niepewny. `send` kończy się błędem, a to, co się stało i co zrobić, wypisał wyżej ksef-cli. Ponowne `ryczalt send` jest bezpieczne: KSeF odrzuci drugą kopię, a ksef-cli pobierze UPO pierwszej. Zapisany już `ksef-NUMER.xml` zostaje, żeby następne `send` mogło wysłać ten sam plik.

Gdy `ksef-NUMER.xml` leży obok szkicu bez UPO, czyli został po wysyłce, która się nie skończyła, `send` mówi o tym przed wywołaniem ksef-cli. ksef-cli wysyła ten sam plik jeszcze raz, jeśli faktura się nie zmieniła, a KSeF odpowiada wtedy UPO, jeśli już ją ma:

```
[ INFO ] ksef-FV-2026-11-001.xml is left from an earlier send that did not finish; ksef-cli sends the same file again when the invoice has not changed, and KSeF then answers with its receipt if it already holds the invoice
```

Po odmowie linia o przygotowanym XML brzmi, bez terminala albo po odpowiedzi nie:

```
[ INFO ] kept the prepared ksef-FV-2026-11-001.xml; ryczalt check warns about it until it is removed
```

a po odpowiedzi tak:

```
[ INFO ] not sent: removed the prepared ksef-FV-2026-11-001.xml; ryczalt send writes it again
```

Wynik `ryczalt send`, gdy ksef-cli nie ma `env=prod` w konfiguracji (domyślnie jest `test`). Dalej wypisuje już sam ksef-cli:

```
[ WARN ] ksef-cli is set to env=test: this goes to the KSeF test environment, not to the real one
[ INFO ] rate 4.3955 PLN per EUR, NBP table 212/A/NBP/2026 of 2026-10-30, as in the revenue register
```

Odmawia, gdy:

- obok faktury jest już `ksef-NUMER.upo.xml` (faktura wygląda na wysłaną),
- żadna faktura nie czeka na wysłanie albo, z `MONTH`, żadna za ten miesiąc pracy,
- czeka kilka faktur, a nie podano `MONTH` (kod wyjścia 2),
- nie znajduje ksef-cli albo `ksef config` zawodzi, nie odpowiada na czas lub nie wypisuje `env=` (patrz wyżej).

Z niepustym `convert_options` dochodzi linia:

```
[ WARN ] ksef-cli has convert_options=--paid: they apply to this invoice too
```

Gdy ksef-cli kończy się kodem 1:

```
Error: ksef: exit status 1; ksef-cli's lines above say what happened
```

`ryczalt send` po wysyłce:

```
Error: no invoice waiting to be sent (every invoice.json has a KSeF number)
```

`ryczalt send 2026-09`, gdy żadna faktura za pracę we wrześniu nie czeka:

```
Error: no invoice for work in 2026-09 is waiting to be sent
```

## `ryczalt sync [-c CONFIG] [--delete] [--dry-run] [--yes|-y]`

Wysyła archiwum do kubełka z `[r2]` poleceniem `aws s3 sync`, z `profile=` i `endpoint=` z konfiguracji. Pomija pliki Syncthing (`.stfolder`, `.stignore`, `.stversions`, `*.sync-conflict-*`). Nigdy nie pobiera. Archiwum jest oryginałem, a kubełek kopią. Przed wysłaniem przegląda pliki `.ksef/meta.json` w całym archiwum (poza tym, co wysyłka pomija) i odmawia, gdy któryś trzyma klucz sesji KSeF jawnym tekstem (`aes_key_hex`), bo wysłałby go do kubełka. Faktur nie czyta, więc kopia nie zależy od tego, czy da się je odczytać. Usuń z tego pliku `aes_key_hex` i `aes_iv_hex`.

- `--delete` usuwa też z kubełka to, czego brakuje w archiwum. Najpierw pyta: `delete from the bucket the files that are not in the archive? [y/N]` (na stderr, domyślnie nie). Z `--dry-run` nie pyta, bo nic nie usuwa.
- `--yes` albo `-y` odpowiada tak na to pytanie.
- `--dry-run` pokazuje, co zostałoby skopiowane.

Gdy na pytanie przy `--delete` odpowiesz nie, nic nie jest wysyłane ani usuwane: polecenie wypisuje `[ INFO ] nothing deleted` i kończy się kodem 0. Bez terminala (albo ze stdin z `/dev/null`, jak daje cron) i bez `--yes` odmawia z kodem 2. `--delete` odmawia z kodem 2 także archiwum, w którym nie ma żadnego folderu `RRRR-MM`, z `--dry-run` czy bez: puste archiwum albo dysk, który nie jest zamontowany, sprawiłyby, że kubełek miałby odpowiadać niczemu i zostałby opróżniony.
Wypisuje liczbę skopiowanych plików i ich ścieżki w kubełku, gdy `aws` skończy:

```
ryczalt sync
[  OK  ] R2 bucket my-invoices: 2 uploaded
  upload  2026-11/invoice.json
  upload  2026-11/ksef-FV-2026-11-001.xml
```

Z `--dry-run` pierwsza linia zaczyna się od `[ INFO ] dry run,` i liczy pliki do wysłania. Z `--delete` liczy też pliki usunięte. Błędy wypisuje `aws`, na stderr.

Bez `bucket=` w `[r2]` polecenie odmawia z kodem 2:

```
Error: no [r2] bucket in the config; sync has nowhere to go
```

Z kluczem sesji w archiwum:

```
Error: not uploading, a session key would go to R2 in clear text:
  2026-09/.ksef/meta.json: KSeF session key in clear text; delete aes_key_hex and aes_iv_hex
```

`--delete` bez terminala i bez `--yes`:

```
Error: --delete asks before it deletes, and there is no terminal to ask on; run it from a terminal, or pass --yes
```

`--delete` w archiwum bez folderu miesiąca:

```
Error: the archive at /home/jan/invoices holds no YYYY-MM folder; refusing --delete, which would empty the bucket
```

## `ryczalt status [-c CONFIG] [--year YEAR] [--today DATE]`

Pokazuje rok miesiąc po miesiącu: przychód z faktur w PLN, ryczałt, składki, termin płatności i to, co jeszcze zostaje do zrobienia. `--year` wybiera inny rok niż ten z dzisiejszej daty; to cztery cyfry zaczynające się od `20`, jak przy `rules`. `--today` udaje inną datę i nie może być puste.

Druga linia podaje dzisiejszą datę, stawkę ryczałtu, fazę ZUS ostatniego pokazanego miesiąca i to, czy liczby roku są oficjalne. Faza to `ulga ZUS`, `preferential ZUS` albo `full ZUS`, z dopiskiem `with chorobowa`, gdy `zus.chorobowa` to `yes`. Gdy ten miesiąc jest zawieszony, jest tam `suspended since RRRR-MM`. Gdy w roku nie ma jeszcze miesiąca działalności do dziś, `status` wypisuje nagłówek, a pod nim `No months of business in YEAR up to today.`

Kolumna `Ryczalt*` to kwota w całości, przed odliczeniem opłaconych składek. Odlicza dopiero PIT-28. `Social` zawiera też Fundusz Pracy i Solidarnościowy (FP/FS).

```
ryczalt 2026
Wed 2026-11-25 | 12% ryczalt | full ZUS with chorobowa | rules official

Month    Invoice         Revenue PLN  Ryczalt*    Social  Health  Due             State
2026-01  FV-2026-02-001    16 852.40     2 022    456.18  498.35  Fri 2026-02-20  [  OK  ]
2026-02  FV-2026-03-001    16 893.20     2 028    456.18  498.35  Fri 2026-03-20  [  OK  ]
2026-03  FV-2026-04-001    17 132.80     2 055    456.18  498.35  Mon 2026-04-20  [  OK  ]
2026-04  FV-2026-05-001    17 014.80     2 042    456.18  830.58  Wed 2026-05-20  [  OK  ]
2026-05  FV-2026-06-001    16 928.80     2 032    456.18  830.58  Mon 2026-06-22  [  OK  ]
2026-06  FV-2026-07-001    17 156.00     2 058    456.18  830.58  Mon 2026-07-20  [  OK  ]
2026-07  FV-2026-08-001    17 238.80     2 069  1 926.76  830.58  Thu 2026-08-20  [  OK  ]
2026-08  FV-2026-09-001    17 331.20     2 080  1 926.76  830.58  Mon 2026-09-21  [  OK  ]
2026-09  FV-2026-10-001    17 491.20     2 099  1 926.76  830.58  Tue 2026-10-20  [  OK  ]
2026-10  FV-2026-11-001    17 582.00     2 110  1 926.76  830.58  Fri 2026-11-20  [ WARN ] late, 2026-11-24
2026-11  -                         -       n/a  1 926.76  830.58  Mon 2026-12-21  in progress

* in full, before deducting paid ZUS (social, half of health); PIT-28 settles the deductions

Year so far   171 621.20 PLN revenue, health bracket 60k-300k

Next payment  Mon 2026-12-21, for 2026-11
  zus             2 757.34  social 1 788.29, health 830.58, FP/FS 138.47
  ryczalt                   not yet invoiced
  total           2 757.34  PLN
  revenue              n/a  Jan-Nov, for the ZUS DRA (block XI, field 13)

1 more note about the archive: ryczalt check
```

Kolumna `State` mówi, jak stoi miesiąc:

| Stan | Znaczenie |
|------|-----------|
| `in progress` | miesiąc trwa (`in progress, zus paid`, gdy składki opłacono) |
| `[  OK  ]` | wszystko opłacone na czas |
| `[ WARN ] late, DATA` | opłacone po terminie, dnia `DATA` |
| `[ WARN ] due today` | termin mija dzisiaj |
| `due in N days` | termin za N dni, z `[ WARN ]` przy 7 dniach lub mniej (z dopiskiem `zus paid`, gdy składki opłacono) |
| `due tomorrow` | termin jest jutro, z `[ WARN ]` (z dopiskiem `zus paid`, gdy składki opłacono) |
| `[ FAIL ] zus, ryczalt` | termin minął, a wymienione nie jest opłacone |
| `[ FAIL ] no invoice; zus unpaid` | brak faktury po terminie, a ZUS nie jest opłacony |
| `[ FAIL ] no invoice; due by DATA` | brak faktury po terminie jej wystawienia, czyli po 15. dniu następnego miesiąca, przesuniętym z weekendu lub święta (art. 106i ust. 1 ustawy o VAT) |
| `[ INFO ] not invoiced yet; due by DATA` | miesiąc minął, faktury jeszcze nie ma, ale termin faktury nie minął |
| `suspended` | miesiąc zawieszenia, nic nie jest należne |

Pod tabelą jest przychód od początku roku z progiem składki zdrowotnej, następna płatność (albo zaległa, jako `Overdue`) i uwagi o archiwum. Dopóki nie zapisano żadnej wpłaty, `status` podpowiada `ryczalt paid --on-due`. Polecenie kończy się kodem 1, gdy któryś miesiąc ma `[ FAIL ]`. Miesiąc, w którym ryczałt wynosi 0, nie jest zaległy, a zawieszony miesiąc z fakturą zalega tylko z ryczałtem: w następnej płatności nie ma dla niego wiersza ZUS.

Wiersz `revenue` pod następną płatnością to przychód od 1 stycznia do końca miesiąca, za który się płaci, bez miesięcy zawieszenia. To kwota, o którą deklaracja ZUS DRA pyta w polu 13 w bloku XI, więc można ją stamtąd przepisać. Jest to sam przychód, niepomniejszony o składki: poradnik ZUS pyta o „kwotę przychodów osiągniętych”, a przedział ryczałtu liczy się od przychodu pomniejszonego o składki na ubezpieczenia społeczne (art. 81 ust. 2g). Dopóki faktury któregoś z tych miesięcy nie ma jeszcze w archiwum, wiersz pokazuje `n/a`; pominięta faktura liczy się jako 0, a dla miesiąca przeniesionego z poprzedniego roku wiersza nie ma.

Dwa ostrzeżenia w grupie `rates` dotyczą faktur, które nie pasują do miesięcy działalności. `FV-1: revenue on 2026-01-31, before tax.business_start; not counted` znaczy, że data przychodu wypada przed początkiem działalności, więc faktura nie wchodzi do roku. `FV-8: revenue in a suspended month (2026-08)` znaczy, że faktura jest liczona, choć miesiąc jest zawieszony. `year` i `forms` wypisują te same dwa. `ewid` zostawia w rejestrze fakturę z datą sprzed początku działalności i wypisuje dla niej pierwsze z ostrzeżeń, więc jego suma może być wyższa niż przychód roku. Kurs, którego NBP jeszcze nie opublikował, jest zgłaszany w tej samej grupie.

Tak wygląda ten sam rok, zanim zapisano wpłaty i wystawiono fakturę za październik:

```
ryczalt 2026
Wed 2026-11-25 | 12% ryczalt | full ZUS with chorobowa | rules official

Month    Invoice         Revenue PLN  Ryczalt*    Social  Health  Due             State
2026-01  FV-2026-02-001    16 852.40     2 022    456.18  498.35  Fri 2026-02-20  [ FAIL ] zus, ryczalt
2026-02  FV-2026-03-001    16 893.20     2 028    456.18  498.35  Fri 2026-03-20  [ FAIL ] zus, ryczalt
...
2026-10  -                         -       n/a  1 926.76  830.58  Fri 2026-11-20  [ FAIL ] no invoice; zus unpaid
2026-11  -                         -       n/a  1 926.76  830.58  Mon 2026-12-21  in progress

* in full, before deducting paid ZUS (social, half of health); PIT-28 settles the deductions

Year so far   154 039.20 PLN revenue, health bracket 60k-300k

Overdue       Fri 2026-02-20, for 2026-01
  zus               954.53  social 456.18, health 498.35
  ryczalt         2 022.00  in full*
  total           2 976.53  PLN
  revenue        16 852.40  Jan, for the ZUS DRA (block XI, field 13)

[ INFO ] no payments recorded yet; if all were paid on time: ryczalt paid --on-due 2026-01..2026-10
```

Od 1 stycznia do 20 maja widok bieżącego roku pokazuje też miesiące poprzedniego roku, w których coś jeszcze czeka: nieopłacone ZUS lub ryczałt albo brak faktury. Są przed miesiącami bieżącego roku i liczą się do następnej płatności oraz do kodu wyjścia. Przychód od początku roku i podpowiedź o zapisaniu wpłat obejmują tylko bieżący rok. Termin 20 maja przesuwa się z weekendu lub święta, jak w `ryczalt year`.

W tym samym czasie przed uwagami jest linia `[ INFO ]` z tym, co zostało do rozliczenia za poprzedni rok: PIT-28 (od 15 lutego do 30 kwietnia) i rozliczenie składki zdrowotnej (do 20 maja). Pozycja znika po swoim terminie. Program nie wie, czy zeznanie złożono ani czy rozliczenie opłacono, więc do tego czasu linia zostaje. Nie ma jej, gdy poprzedni rok był w całości zawieszony.

`status --today 2027-01-10`. Kwota składki zdrowotnej na 2027 nie jest jeszcze opublikowana, stąd `n/a` w kolumnie `Health`:

```
ryczalt 2027
Sun 2027-01-10 | 12% ryczalt | full ZUS with chorobowa | rules unknown

Month    Invoice  Revenue PLN  Ryczalt*    Social  Health  Due             State
2026-11  -                  -       n/a  1 926.76  830.58  Mon 2026-12-21  [ FAIL ] no invoice; zus unpaid
2026-12  -                  -       n/a  1 926.76  830.58  Wed 2027-01-20  [ INFO ] not invoiced yet; due by 2027-01-15
2027-01  -                  -       n/a  2 052.15     n/a  Mon 2027-02-22  in progress

* in full, before deducting paid ZUS (social, half of health); PIT-28 settles the deductions

Year so far   0.00 PLN revenue, health bracket up to 60k

Overdue       Mon 2026-12-21, for 2026-11
  zus             2 757.34  social 1 788.29, health 830.58, FP/FS 138.47
  ryczalt                   not yet invoiced
  total           2 757.34  PLN

[ INFO ] 2026 still to settle: PIT-28 between 2027-02-15 and 2027-04-30, health settlement by 2027-05-20 (ryczalt year)

1 more note about the archive: ryczalt check
```

## `ryczalt paid [-c CONFIG] [--on DATE | --on-due] PERIOD [KIND [AMOUNT]]`

```
ryczalt paid [-c CONFIG] --list [YEAR]
```

Zapisuje wpłatę za miesiąc (`2026-10`) albo za zakres miesięcy (`2026-01..2026-10`) w jednym roku. Wpłaty trafiają do pliku `payments.HOST.csv` w folderze roku wpłaty, w archiwum. Plik tylko się dopisuje.

`KIND` to `zus` (składka społeczna, zdrowotna i FP/FS w należnych kwotach), `social`, `health`, `fpfs` albo `ryczalt`. Bez `KIND` program zapisuje `zus` i `ryczalt`, każde w należnej kwocie. Dla miesiąca jeszcze niezafakturowanego zapisuje tylko ZUS.

- Domyślnie wpłata jest z dzisiaj. `--on DATE` ustawia inną datę, `--on-due` termin każdego miesiąca.
- `AMOUNT` zapisuje inną kwotę albo kolejną wpłatę (`1758`, `830.58` albo `830,58`).
- `--list [YEAR]` pokazuje wpłaty zapisane w danym roku albo za jego miesiące, wraz z identyfikatorami. Bez roku bierze bieżący. Drugi zapis tego samego przelewu, który się nie liczy, też jest na liście, z dopiskiem `(not counted)` przy rodzaju.

`ryczalt paid 2025-12 social 456.18 --on 2026-01-20`:

```
[  OK  ] 20260120-59a00d  2025-12 social      456.18 PLN  paid 2026-01-20
[ INFO ] recorded in /home/jan/invoices/2026/payments.laptop.csv
```

`ryczalt paid --on-due 2026-01..2026-03`:

```
[  OK  ] 20260220-48ce0d  2026-01 social      456.18 PLN  paid 2026-02-20
[  OK  ] 20260220-721c4d  2026-01 health      498.35 PLN  paid 2026-02-20
[  OK  ] 20260220-47413c  2026-01 ryczalt   2 022.00 PLN  paid 2026-02-20
[  OK  ] 20260320-979fda  2026-02 social      456.18 PLN  paid 2026-03-20
...
```

Gdy część jest już zapisana, `paid` zostawia ją i mówi o tym. Kolejną wpłatę zapiszesz tylko z `KIND` i `AMOUNT`:

`ryczalt paid 2026-10` po zapisaniu tego miesiąca:

```
[ INFO ] already recorded, left as is: 2026-10 social, 2026-10 health, 2026-10 fpfs, 2026-10 ryczalt
Error: nothing new to record; a further payment needs a KIND and an AMOUNT
```

`ryczalt paid --list 2026`:

```
Id               Paid on     For      Kind          PLN
20260120-59a00d  2026-01-20  2025-12  social     456.18
20260120-3512ac  2026-01-20  2025-12  health     498.35
20260220-48ce0d  2026-02-20  2026-01  social     456.18
20260220-721c4d  2026-02-20  2026-01  health     498.35
20260220-47413c  2026-02-20  2026-01  ryczalt  2 022.00
...
```

Odmawia, gdy:

- `--on` i `--on-due` podano razem, albo data jest w przyszłości: sam `--on` albo termin miesiąca, który zapisałby `--on-due` (wpłata jest zapisywana jako dokonana),
- nie da się odczytać pliku wpłat w archiwum: `paid` podaje jego nazwę i niczego nie zapisuje, dopóki nie zostanie naprawiony (dopisałby do pliku, którego nie widzi; `--list` działa). Argumenty są sprawdzane, zanim program przeczyta konfigurację, więc zły sposób użycia kończy się kodem 2, także gdy plik jest nieczytelny,
- `--list` podano z `--on` albo `--on-due` (`--list shows payments and records none, so it takes neither --on nor --on-due`, kod wyjścia 2),
- `PERIOD` nie jest miesiącem ani zakresem, albo zakres nie biegnie do przodu w jednym roku,
- wpłata jest sprzed początku miesiąca,
- miesiąc nie jest miesiącem działalności do dziś,
- `AMOUNT` podano dla `zus`, bez `KIND` albo dla zakresu, albo nie jest liczbą jak `1758` czy `830.58`,
- należna kwota nie jest jeszcze znana. Podaj wtedy `AMOUNT`,
- wszystko jest już zapisane. Nic nowego do zapisania.

`ryczalt paid 2026-11 ryczalt`, gdy listopad nie jest jeszcze zafakturowany:

```
Error: 2026-11 ryczalt: the amount due is not known yet; record it with: ryczalt paid 2026-11 ryczalt AMOUNT
```

Każde polecenie, które czyta wpłaty (`paid`, `status`, `year`, `forms`, `check`), ostrzega w grupie `payments`, gdy:

- ten sam identyfikator jest w dwóch plikach (`payment id ID is in both FILE and FILE; counted once`),
- ten sam przelew zapisano na dwóch komputerach pod różnymi identyfikatorami: ten sam miesiąc, rodzaj, kwota i data w dwóch plikach. Liczy się raz, a ostrzeżenie podaje oba identyfikatory i mówi, że anulowanie któregokolwiek zostawia jeden (`only ID counts; if it was recorded twice, void either one and the other stays: ryczalt void ID or ryczalt void ID`). `ryczalt paid --list` pokazuje oba wiersze, a ten, który się nie liczy, ma przy rodzaju dopisek `(not counted)`,
- nie da się odczytać pliku (`FILE: ...; the whole file is left out until it is fixed`),
- plik wygląda na kopię konfliktu Syncthing (`FILE: looks like a sync conflict copy; merge it by hand and delete it`).

## `ryczalt void [-c CONFIG] ID...`

Anuluje wpłaty o podanych identyfikatorach (z `ryczalt paid --list`). Nic nie usuwa: dopisuje wiersz anulujący. Przyjmuje identyfikator każdego z dwóch wierszy tego samego przelewu zapisanego na dwóch komputerach, także tego, który się nie liczy: po anulowaniu któregokolwiek zostaje jeden wiersz i ostrzeżenie znika. Odmawia, gdy wpłaty nie ma albo jest już anulowana, a tak jak `paid` także wtedy, gdy nie da się odczytać pliku wpłat: wiersz anulujący trafia do tego samego pliku, więc nie zobaczyłby jego zawartości.

`ryczalt void` z identyfikatorem z listy:

```
[  OK  ] voided 20261124-4590e7 (/home/jan/invoices/2026/payments.laptop.csv)
```

Ponowne anulowanie tej samej wpłaty:

```
Error: no payment 20261124-4590e7 (or it is voided already)
```

## `ryczalt year [-c CONFIG] [--today DATE] [YEAR]`

Podsumowanie roku: kwoty do PIT-28 i roczne rozliczenie składki zdrowotnej. Do końca maja bierze rok poprzedni, potem bieżący. Przyjmuje też `--today DATE`. `year` i `forms` wypisują ostrzeżenia w grupach. `rates`: `no NBP rate yet for NUMBERS: their revenue is unknown, so revenue, tax and the settlements that depend on it show n/a`. `invoices`: `no invoice for Apr-Jul, and its deadline has passed: counted as a month without revenue`. `payments`: `nothing recorded for 2025-12: its ZUS, paid in January 2026, is deducted in 2026; record it, e.g. ryczalt paid 2025-12 social AMOUNT --on 2026-01-20 (and health)`, a gdy za rok nie zapisano żadnej składki społecznej ani zdrowotnej, `no social or health contribution recorded as paid in 2026: nothing is deducted; record them, e.g. ryczalt paid 2026-01 social AMOUNT --on 2026-02-20 (and health)`. W grupie `rates` są też dwa ostrzeżenia o fakturach poza miesiącami działalności, opisane przy `status`, a w grupie `payments` ostrzeżenia o wpłatach, opisane przy `paid`. Szczegóły i przykład w [Rozliczeniu roku](year.md).

## `ryczalt ewid [-c CONFIG] [--csv | --jpk [--correction]] [YEAR]`

Ewidencja przychodów roku jako tabela, plik CSV (`--csv`) albo plik JPK_EWP(4) (`--jpk`). `--correction` działa tylko z `--jpk`. `--jpk` wymaga w konfiguracji sekcji `[jpk]`. Odmawia zapisania pliku, który schemat by odrzucił: rok bez przychodu (`the register has no rows, and a JPK_EWP file needs at least one`, kod wyjścia 1), brak danych z `[jpk]` albo NIP-u, wiersz bez numeru dokumentu albo stawka spoza ustawy. Domyślny rok jak w `year`. Z `--csv` lub `--jpk` niczego nie zapisuje i kończy się kodem 1, gdy nie da się pobrać kursu NBP dla faktury, wymieniając ją; tabela wypisuje to, co ma, ostrzega na stderr i kończy się kodem 1. Szczegóły w [Rozliczeniu roku](year.md).

## `ryczalt forms [-c CONFIG] [--today DATE] [YEAR]`

Co wpisać w PIT-28(28) i w bloku XII ZUS DRA za kwiecień, pole po polu. Domyślny rok jak w `year`. Przyjmuje też `--today DATE`. Odmawia, z kodem 1, gdy nie da się pobrać kursu NBP dla faktury. Szczegóły w [Rozliczeniu roku](year.md).

## `ryczalt check [-c CONFIG]`

Pokazuje wszystko, co warto wiedzieć o archiwum, poza tym, co widać w `status`. Ustalenia są w grupach. Grupa z co najmniej jednym ostrzeżeniem ma `[ WARN ]`, a grupa tylko z informacjami `[ INFO ]`.

Ostrzeżenia:

- `security`: klucz sesji KSeF zapisany jawnym tekstem w `.ksef/meta.json`.
- `archive`: kopia konfliktu Syncthing w folderze miesiąca; szkic różniący się od XML wysłanego do KSeF (liczy się XML); pozostawiony `ksef-NUMER.xml` bez UPO i bez numeru KSeF, który liczy się jako wystawiony (tylko faktura wystawiona od 1 kwietnia 2026, wcześniej nie ma czego pobierać; jeśli został wysłany, pobierz potwierdzenie poleceniem `ksef status`, a jeśli nie, usuń plik); plik, którego nie da się odczytać, pominięty.
- `KSeF`: faktura bez numeru KSeF w archiwum (ani UPO, ani `.ksef/meta.json`).
- `drafts`: szkic, w którym zdanie o okresie pracy w warunkach płatności wskazuje inny miesiąc niż miesiąc przed datą wystawienia. Zdanie jest używane, więc praca liczy się za ten miesiąc, a przychód może przesunąć się do innego miesiąca, nawet roku. Zdanie skopiowane z wcześniejszej faktury robi to po cichu, dlatego `check` podaje plik, treść zdania i miesiąc, za który praca się liczy.
- `invoicing`: nabywca z UE zidentyfikowany inaczej niż numerem VAT (też w szkicu, także gdy nie ma żadnego identyfikatora; numer VAT bez przedrostka kraju albo błędny jest nazwany osobno) oraz faktura wystawiona po terminie, czyli po 15. dniu miesiąca po pracy.
- `payments`: ostrzeżenia o wpłatach, opisane przy `paid`.

Same informacje:

- `KSeF`: nie zachowano UPO (numer KSeF pochodzi z `.ksef/meta.json`) oraz faktura, którą KSeF zapisał jako `Offline`, czyli wysłaną po dacie wystawienia.
- `archive`: faktura wystawiona przez inny NIP niż twój, pominięta; plik większy niż 10 MB, pominięty jako nie faktura.
- `drafts`: szkic z inną datą niż wysłany dla niego XML oraz zdanie o okresie pracy w warunkach płatności, którego nie użyto (jest sprzed faktury o więcej niż trzy miesiące, późniejsze od niej albo nie da się go odczytać), więc pracę liczy się za miesiąc przed datą wystawienia.

Kontrole terminu wystawienia i nabywcy obejmują wszystkie faktury. Brak numeru KSeF sprawdza się tylko przy fakturach wystawionych od 1 kwietnia 2026. Do 31 grudnia 2026 podatnik, którego faktury wystawiane poza KSeF nie przekraczają 10 000 zł miesięcznie, może jeszcze wystawiać je poza KSeF. Program tego nie wie i zgłasza takie faktury.

Gdy ksef-cli jest zainstalowany (`ksef` z `PATH` albo `bin=` z sekcji `[ksef]`), `check` na koniec uruchamia `ksef selfcheck`. Ten loguje się do KSeF tokenem, więc token, którego KSeF już nie przyjmuje, wychodzi tutaj, a nie przy wysyłce następnej faktury. Bez ksef-cli tego kroku nie ma. `bin=` wskazujący na program, którego nie ma, to błąd.

Kończy się kodem 1, gdy któraś z grup jest ostrzeżeniem, a nie samą informacją, albo gdy `ksef selfcheck` się nie powiedzie.

```
ryczalt check
/home/jan/invoices | 10 invoices | 36 payments

[ WARN ] archive
         2026-11/ksef-FV-2026-11-001.sync-conflict-20261201-101010-ABCDEFG.xml: looks like a sync conflict copy; compare it with the original and delete it
[ WARN ] invoicing
         FV-2026-10-001: the EU buyer is identified by DE HRB 12345 and not by a VAT number. The revenue register needs the buyer's tax identifier, and for services to a business in the EU that is its VAT number.
         FV-2026-11-001: issued 2026-11-25, after the deadline 2026-11-16 (art. 106i ust. 1 ustawy o VAT)
[ WARN ] drafts
         2026-12/invoice.json: the payment terms say "from 01 October 2026 to 31 October 2026", so the work counts for 2026-10 and not for 2026-11, the month before the invoice date 2026-12-01; if the sentence is left over from an earlier invoice, correct it
```

Numer VAT bez przedrostka kraju, albo z przedrostkiem i błędną resztą, brzmi tak:

```
FV-2026-10-001: the EU buyer's VAT number "123456789" is not a valid VAT number (two letters of the country, then 1 to 12 letters or digits), so it is not read as one and the buyer is identified by nothing (BrakID). Write it with the prefix of the country, like DE123456789.
```

## `ryczalt rules [YEAR]`

Wypisuje liczby, z których program liczy składki w danym roku, ze źródłem i statusem (oficjalna, prognoza, jeszcze niepublikowana), oraz wynikające z nich miesięczne składki. `YEAR` to cztery cyfry zaczynające się od `20`, domyślnie bieżący rok. Nie czyta konfiguracji. Znaczenie każdej liczby opisuje [Jak liczy](rules.md).

```
Rules for 2026, in PLN
  minimum wage                           4 806.00  official  https://www.zus.pl/baza-wiedzy/skladki-wskazniki-odsetki/skladki/wysokosc-skladek-na-ubezpieczenia-spoleczne
  forecast average wage                  9 420.00  official  https://www.zus.pl/baza-wiedzy/skladki-wskazniki-odsetki/skladki/wysokosc-skladek-na-ubezpieczenia-spoleczne
  average wage, Q4 of the year before    9 228.64  official  https://www.biznes.gov.pl/pl/portal/001052

Monthly contributions
  health, yearly revenue up to 60 000      498.35
  health, up to 300 000                    830.58
  health, above 300 000                  1 495.04
  social, preferential                     456.18  420.86 without chorobowa
  social, full                           1 788.29  1 649.82 without chorobowa
  FP/FS, full phase only                   138.47
```

## `ryczalt version`

Wypisuje wersję programu. Działa też jako `ryczalt --version` i `ryczalt -v`.

## Kody wyjścia

| Kod | Znaczenie |
|-----|-----------|
| 0 | powodzenie |
| 1 | błąd, albo raport z czymś do poprawy (`status`, `check` i `ewid`, gdy faktury brakuje z powodu kursu NBP) |
| 2 | błędne użycie: nieznane polecenie, zły argument lub flaga, błąd w konfiguracji |
| 3 | konfiguracja opisuje nieobsługiwany układ, np. `form=liniowy`, a nic innego w konfiguracji nie jest błędne (przy jakimkolwiek innym błędzie kod to 2) |

Nieznane polecenie:

```
Error: unknown subcommand "frobnicate" - run ryczalt -h for the list
```

Kolory pojawiają się tylko w terminalu. Wyłącza je zmienna `NO_COLOR` o niepustej wartości albo `TERM=dumb`. Przekierowane wyjście jest zawsze bez kolorów.
