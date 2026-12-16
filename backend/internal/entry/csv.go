package entry

import (
	"bytes"
	"encoding/csv"
	"strconv"
	"time"

	"github.com/DujinA/spendulum/backend/internal/fx"
)

type File struct {
	Name    string
	Content []byte
}

func toCSV(entries []Entry, book *fx.RateBook) []byte {
	var out bytes.Buffer

	w := csv.NewWriter(&out)
	write := func(record ...string) {
		_ = w.Write(record)
		w.Flush()
		// RFC 4180 ends a record with CRLF; the writer's UseCRLF would also rewrite the line breaks inside a note.
		out.Truncate(out.Len() - 1)
		out.WriteString("\r\n")
	}

	write("kind", "entry_date", "amount", "currency", "vendor", "category", "note", "converted_amount", "converted_currency", "provisional")

	for _, e := range entries {
		var amount, currency, provisional string
		if c := e.Converted; c != nil {
			amount, currency, provisional = book.Decimal(c.Amount, c.Currency), c.Currency, strconv.FormatBool(c.Provisional)
		}

		write(
			string(e.Kind), e.EntryDate.Format(time.DateOnly), book.Decimal(e.Amount, e.Currency), e.Currency,
			e.VendorName, e.CategoryName, e.Note, amount, currency, provisional,
		)
	}

	return out.Bytes()
}
