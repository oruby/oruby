package gosqlpostgres

import (
	"strings"

	"github.com/oruby/oruby"
	"github.com/oruby/oruby/goext/gosql"
	"github.com/oruby/oruby/goext/pg"
	"github.com/oruby/oruby/rt"
)

// columnDecoder makes a column's text a Ruby value.
type columnDecoder func(mrb *oruby.MrbState, text string) (oruby.Value, error)

// decoderFor is what a pg decoder object does, in Go for decimals and
// timestamps. What Go does not read (infinity, NaN, BC) the object decodes.
func decoderFor(mrb *oruby.MrbState, decoder oruby.Value) columnDecoder {
	ruby := func(mrb *oruby.MrbState, text string) (oruby.Value, error) {
		return rt.Funcall(mrb, decoder, "decode", mrb.StrNew(text))
	}
	class, ok := strings.CutPrefix(mrb.ClassOf(decoder).Name(), "PG::TextDecoder::")
	if !ok {
		return ruby
	}
	if parse := pg.TimestampDecoder(class); parse != nil {
		timeCls := mrb.ClassGet("Time")
		return func(mrb *oruby.MrbState, text string) (oruby.Value, error) {
			t, ok := parse([]byte(text))
			if !ok {
				return ruby(mrb, text)
			}
			return mrb.DataWrapInterface(timeCls, t).Value(), nil
		}
	}
	if class == "Numeric" {
		return func(mrb *oruby.MrbState, text string) (oruby.Value, error) {
			if strings.Trim(text, "-.0123456789") != "" || !mrb.ClassDefined("BigDecimal") {
				return ruby(mrb, text) // which loads bigdecimal
			}
			return rt.Funcall(mrb, mrb.ClassGet("BigDecimal").Value(), "__new", mrb.StrNew(text), oruby.Int(0), mrb.TrueValue())
		}
	}
	return ruby
}

// decodeRows(result, decoders) is result.rows with the text of columns whose
// type OID has a decoder in the Hash decoders decoded.
func decodeRows(mrb *oruby.MrbState, _ oruby.Value) oruby.MrbValue {
	args := mrb.GetArgs()
	res, ok := gosql.ResultOf(mrb, args.Item(0))
	decoders := args.Item(1)
	if !ok || !decoders.IsHash() {
		return mrb.Raise(mrb.ETypeError(), "expected a GoSQL::Result and a Hash")
	}
	columns := make([]columnDecoder, len(res.Columns))
	for i, oid := range res.TypeOIDs {
		if d := mrb.HashGet(decoders, mrb.Int64Value(int64(oid))); !d.IsNil() {
			columns[i] = decoderFor(mrb, d)
		}
	}
	rows := mrb.AryNewCapa(len(res.Rows))
	for _, values := range res.Rows {
		ai := mrb.GCArenaSave()
		row := mrb.AryNewCapa(len(values))
		for i, v := range values {
			text, isText := v.(string)
			if !isText || columns[i] == nil {
				mrb.AryPush(row, gosql.RubyValue(mrb, v))
				continue
			}
			value, err := columns[i](mrb, text)
			if err != nil {
				return mrb.RaiseError(err)
			}
			mrb.AryPush(row, value)
		}
		mrb.AryPush(rows, row.Value())
		mrb.GCArenaRestore(ai)
	}
	return rows.Value()
}
