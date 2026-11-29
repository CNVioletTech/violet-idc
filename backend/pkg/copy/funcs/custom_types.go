package funcs

import (
	"encoding/json"
	"reflect"
	"time"
	"unsafe"

	"Printf/backend_template/pkg/postgres/types"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
	"google.golang.org/protobuf/types/known/structpb"
)

const defaultTimeLayout = "2006-01-02 15:04:05"

func registerZeroNullText() {
	tText := reflect.TypeOf(zeronull.Text(""))
	tString := reflect.TypeOf("")
	tPString := reflect.TypeOf((*string)(nil))

	Set(tText, tString, func(dst, src unsafe.Pointer) {
		*(*zeronull.Text)(dst) = zeronull.Text(*(*string)(src))
	})
	Set(tText, tPString, func(dst, src unsafe.Pointer) {
		ps := *(**string)(src)
		if ps == nil {
			*(*zeronull.Text)(dst) = zeronull.Text("")
			return
		}
		*(*zeronull.Text)(dst) = zeronull.Text(*ps)
	})
	Set(tString, tText, func(dst, src unsafe.Pointer) {
		*(*string)(dst) = string(*(*zeronull.Text)(src))
	})
	Set(tPString, tText, func(dst, src unsafe.Pointer) {
		setStringPtr(dst, string(*(*zeronull.Text)(src)))
	})
}

func registerZeroNullInts() {
	// Int8 <-> int64
	tInt8 := reflect.TypeOf(zeronull.Int8(0))
	tInt64 := reflect.TypeOf(int64(0))
	tPInt64 := reflect.TypeOf((*int64)(nil))
	Set(tInt8, tInt64, func(dst, src unsafe.Pointer) {
		*(*zeronull.Int8)(dst) = zeronull.Int8(*(*int64)(src))
	})
	Set(tInt8, tPInt64, func(dst, src unsafe.Pointer) {
		ps := *(**int64)(src)
		if ps == nil {
			*(*zeronull.Int8)(dst) = zeronull.Int8(0)
			return
		}
		*(*zeronull.Int8)(dst) = zeronull.Int8(*ps)
	})
	Set(tInt64, tInt8, func(dst, src unsafe.Pointer) {
		*(*int64)(dst) = int64(*(*zeronull.Int8)(src))
	})
	Set(tPInt64, tInt8, func(dst, src unsafe.Pointer) {
		setInt64Ptr(dst, int64(*(*zeronull.Int8)(src)))
	})

	// Int4 <-> int32
	tInt4 := reflect.TypeOf(zeronull.Int4(0))
	tInt32 := reflect.TypeOf(int32(0))
	tPInt32 := reflect.TypeOf((*int32)(nil))
	Set(tInt4, tInt32, func(dst, src unsafe.Pointer) {
		*(*zeronull.Int4)(dst) = zeronull.Int4(*(*int32)(src))
	})
	Set(tInt4, tPInt32, func(dst, src unsafe.Pointer) {
		ps := *(**int32)(src)
		if ps == nil {
			*(*zeronull.Int4)(dst) = zeronull.Int4(0)
			return
		}
		*(*zeronull.Int4)(dst) = zeronull.Int4(*ps)
	})
	Set(tInt32, tInt4, func(dst, src unsafe.Pointer) {
		*(*int32)(dst) = int32(*(*zeronull.Int4)(src))
	})
	Set(tPInt32, tInt4, func(dst, src unsafe.Pointer) {
		setInt32Ptr(dst, int32(*(*zeronull.Int4)(src)))
	})

	// Int2 <-> int16
	tInt2 := reflect.TypeOf(zeronull.Int2(0))
	tInt16 := reflect.TypeOf(int16(0))
	tPInt16 := reflect.TypeOf((*int16)(nil))
	Set(tInt2, tInt16, func(dst, src unsafe.Pointer) {
		*(*zeronull.Int2)(dst) = zeronull.Int2(*(*int16)(src))
	})
	Set(tInt2, tPInt16, func(dst, src unsafe.Pointer) {
		ps := *(**int16)(src)
		if ps == nil {
			*(*zeronull.Int2)(dst) = zeronull.Int2(0)
			return
		}
		*(*zeronull.Int2)(dst) = zeronull.Int2(*ps)
	})
	Set(tInt16, tInt2, func(dst, src unsafe.Pointer) {
		*(*int16)(dst) = int16(*(*zeronull.Int2)(src))
	})
	Set(tPInt16, tInt2, func(dst, src unsafe.Pointer) {
		setInt16Ptr(dst, int16(*(*zeronull.Int2)(src)))
	})
}

func registerZeroNullFloat() {
	tFloat8 := reflect.TypeOf(zeronull.Float8(0))
	tFloat64 := reflect.TypeOf(float64(0))
	tPFloat64 := reflect.TypeOf((*float64)(nil))
	Set(tFloat8, tFloat64, func(dst, src unsafe.Pointer) {
		*(*zeronull.Float8)(dst) = zeronull.Float8(*(*float64)(src))
	})
	Set(tFloat8, tPFloat64, func(dst, src unsafe.Pointer) {
		ps := *(**float64)(src)
		if ps == nil {
			*(*zeronull.Float8)(dst) = zeronull.Float8(0)
			return
		}
		*(*zeronull.Float8)(dst) = zeronull.Float8(*ps)
	})
	Set(tFloat64, tFloat8, func(dst, src unsafe.Pointer) {
		*(*float64)(dst) = float64(*(*zeronull.Float8)(src))
	})
	Set(tPFloat64, tFloat8, func(dst, src unsafe.Pointer) {
		setFloat64Ptr(dst, float64(*(*zeronull.Float8)(src)))
	})
}

func registerTimeConversions() {
	tTime := reflect.TypeOf(time.Time{})
	tPTime := reflect.TypeOf((*time.Time)(nil))
	tString := reflect.TypeOf("")
	tPString := reflect.TypeOf((*string)(nil))
	tInt64 := reflect.TypeOf(int64(0))
	tPInt64 := reflect.TypeOf((*int64)(nil))

	// string -> time.Time
	Set(tTime, tString, func(dst, src unsafe.Pointer) {
		s := *(*string)(src)
		t, err := time.Parse(defaultTimeLayout, s)
		if err != nil {
			*(*time.Time)(dst) = time.Time{}
			return
		}
		*(*time.Time)(dst) = t
	})
	// *string -> time.Time
	Set(tTime, tPString, func(dst, src unsafe.Pointer) {
		ps := *(**string)(src)
		if ps == nil {
			*(*time.Time)(dst) = time.Time{}
			return
		}
		t, err := time.Parse(defaultTimeLayout, *ps)
		if err != nil {
			*(*time.Time)(dst) = time.Time{}
			return
		}
		*(*time.Time)(dst) = t
	})
	// time.Time -> string
	Set(tString, tTime, func(dst, src unsafe.Pointer) {
		t := *(*time.Time)(src)
		*(*string)(dst) = t.Format(defaultTimeLayout)
	})
	// time.Time -> *string
	Set(tPString, tTime, func(dst, src unsafe.Pointer) {
		setStringPtr(dst, (*time.Time)(src).Format(defaultTimeLayout))
	})
	// int64 -> time.Time
	Set(tTime, tInt64, func(dst, src unsafe.Pointer) {
		*(*time.Time)(dst) = time.Unix(*(*int64)(src), 0)
	})
	// *int64 -> time.Time
	Set(tTime, tPInt64, func(dst, src unsafe.Pointer) {
		ps := *(**int64)(src)
		if ps == nil {
			*(*time.Time)(dst) = time.Time{}
			return
		}
		*(*time.Time)(dst) = time.Unix(*ps, 0)
	})
	// time.Time -> int64
	Set(tInt64, tTime, func(dst, src unsafe.Pointer) {
		*(*int64)(dst) = (*time.Time)(src).Unix()
	})
	// time.Time -> *int64
	Set(tPInt64, tTime, func(dst, src unsafe.Pointer) {
		setInt64Ptr(dst, (*time.Time)(src).Unix())
	})
	// *time.Time -> string
	Set(tString, tPTime, func(dst, src unsafe.Pointer) {
		ps := *(**time.Time)(src)
		if ps == nil {
			*(*string)(dst) = ""
			return
		}
		*(*string)(dst) = ps.Format(defaultTimeLayout)
	})
	// *time.Time -> *string
	Set(tPString, tPTime, func(dst, src unsafe.Pointer) {
		ps := *(**time.Time)(src)
		if ps == nil {
			return
		}
		setStringPtr(dst, ps.Format(defaultTimeLayout))
	})
}

func registerJsonTimeConversions() {
	tJsonTime := reflect.TypeOf(types.JsonTime(time.Time{}))
	tZeroNullJsonTime := reflect.TypeOf(types.ZeroNullJsonTime(time.Time{}))
	tTime := reflect.TypeOf(time.Time{})
	tPTime := reflect.TypeOf((*time.Time)(nil))
	tString := reflect.TypeOf("")
	tPString := reflect.TypeOf((*string)(nil))
	tInt64 := reflect.TypeOf(int64(0))
	tPInt64 := reflect.TypeOf((*int64)(nil))

	// JsonTime -> string
	Set(tString, tJsonTime, func(dst, src unsafe.Pointer) {
		j := *(*types.JsonTime)(src)
		*(*string)(dst) = j.ToTime().Format(defaultTimeLayout)
	})
	// JsonTime -> *string
	Set(tPString, tJsonTime, func(dst, src unsafe.Pointer) {
		j := *(*types.JsonTime)(src)
		setStringPtr(dst, j.ToTime().Format(defaultTimeLayout))
	})
	// string -> JsonTime
	Set(tJsonTime, tString, func(dst, src unsafe.Pointer) {
		s := *(*string)(src)
		t, err := time.Parse(defaultTimeLayout, s)
		if err != nil {
			*(*types.JsonTime)(dst) = types.JsonTime(time.Time{})
			return
		}
		*(*types.JsonTime)(dst) = types.JsonTime(t)
	})
	// *string -> JsonTime
	Set(tJsonTime, tPString, func(dst, src unsafe.Pointer) {
		ps := *(**string)(src)
		if ps == nil {
			*(*types.JsonTime)(dst) = types.JsonTime(time.Time{})
			return
		}
		t, err := time.Parse(defaultTimeLayout, *ps)
		if err != nil {
			*(*types.JsonTime)(dst) = types.JsonTime(time.Time{})
			return
		}
		*(*types.JsonTime)(dst) = types.JsonTime(t)
	})
	// JsonTime -> time.Time
	Set(tTime, tJsonTime, func(dst, src unsafe.Pointer) {
		*(*time.Time)(dst) = (*types.JsonTime)(src).ToTime()
	})
	// JsonTime -> *time.Time
	Set(tPTime, tJsonTime, func(dst, src unsafe.Pointer) {
		setTimePtr(dst, (*types.JsonTime)(src).ToTime())
	})
	// time.Time -> JsonTime
	Set(tJsonTime, tTime, func(dst, src unsafe.Pointer) {
		*(*types.JsonTime)(dst) = types.JsonTime(*(*time.Time)(src))
	})
	// *time.Time -> JsonTime
	Set(tJsonTime, tPTime, func(dst, src unsafe.Pointer) {
		ps := *(**time.Time)(src)
		if ps == nil {
			*(*types.JsonTime)(dst) = types.JsonTime(time.Time{})
			return
		}
		*(*types.JsonTime)(dst) = types.JsonTime(*ps)
	})
	// JsonTime -> int64
	Set(tInt64, tJsonTime, func(dst, src unsafe.Pointer) {
		*(*int64)(dst) = (*types.JsonTime)(src).ToTime().Unix()
	})
	// JsonTime -> *int64
	Set(tPInt64, tJsonTime, func(dst, src unsafe.Pointer) {
		setInt64Ptr(dst, (*types.JsonTime)(src).ToTime().Unix())
	})
	// int64 -> JsonTime
	Set(tJsonTime, tInt64, func(dst, src unsafe.Pointer) {
		*(*types.JsonTime)(dst) = types.JsonTime(time.Unix(*(*int64)(src), 0))
	})
	// *int64 -> JsonTime
	Set(tJsonTime, tPInt64, func(dst, src unsafe.Pointer) {
		ps := *(**int64)(src)
		if ps == nil {
			*(*types.JsonTime)(dst) = types.JsonTime(time.Time{})
			return
		}
		*(*types.JsonTime)(dst) = types.JsonTime(time.Unix(*ps, 0))
	})

	// ZeroNullJsonTime -> string
	Set(tString, tZeroNullJsonTime, func(dst, src unsafe.Pointer) {
		j := *(*types.ZeroNullJsonTime)(src)
		t := j.ToTime()
		if t.IsZero() {
			*(*string)(dst) = ""
			return
		}
		*(*string)(dst) = t.Format(defaultTimeLayout)
	})
	// ZeroNullJsonTime -> *string
	Set(tPString, tZeroNullJsonTime, func(dst, src unsafe.Pointer) {
		j := *(*types.ZeroNullJsonTime)(src)
		t := j.ToTime()
		if t.IsZero() {
			setStringPtr(dst, "")
			return
		}
		setStringPtr(dst, t.Format(defaultTimeLayout))
	})
	// string -> ZeroNullJsonTime
	Set(tZeroNullJsonTime, tString, func(dst, src unsafe.Pointer) {
		s := *(*string)(src)
		if s == "" {
			*(*types.ZeroNullJsonTime)(dst) = types.ZeroNullJsonTime(time.Time{})
			return
		}
		t, err := time.Parse(defaultTimeLayout, s)
		if err != nil {
			*(*types.ZeroNullJsonTime)(dst) = types.ZeroNullJsonTime(time.Time{})
			return
		}
		*(*types.ZeroNullJsonTime)(dst) = types.ZeroNullJsonTime(t)
	})
	// *string -> ZeroNullJsonTime
	Set(tZeroNullJsonTime, tPString, func(dst, src unsafe.Pointer) {
		ps := *(**string)(src)
		if ps == nil || *ps == "" {
			*(*types.ZeroNullJsonTime)(dst) = types.ZeroNullJsonTime(time.Time{})
			return
		}
		t, err := time.Parse(defaultTimeLayout, *ps)
		if err != nil {
			*(*types.ZeroNullJsonTime)(dst) = types.ZeroNullJsonTime(time.Time{})
			return
		}
		*(*types.ZeroNullJsonTime)(dst) = types.ZeroNullJsonTime(t)
	})
	// ZeroNullJsonTime -> time.Time
	Set(tTime, tZeroNullJsonTime, func(dst, src unsafe.Pointer) {
		*(*time.Time)(dst) = (*types.ZeroNullJsonTime)(src).ToTime()
	})
	// ZeroNullJsonTime -> *time.Time
	Set(tPTime, tZeroNullJsonTime, func(dst, src unsafe.Pointer) {
		setTimePtr(dst, (*types.ZeroNullJsonTime)(src).ToTime())
	})
	// time.Time -> ZeroNullJsonTime
	Set(tZeroNullJsonTime, tTime, func(dst, src unsafe.Pointer) {
		*(*types.ZeroNullJsonTime)(dst) = types.ZeroNullJsonTime(*(*time.Time)(src))
	})
	// *time.Time -> ZeroNullJsonTime
	Set(tZeroNullJsonTime, tPTime, func(dst, src unsafe.Pointer) {
		ps := *(**time.Time)(src)
		if ps == nil {
			*(*types.ZeroNullJsonTime)(dst) = types.ZeroNullJsonTime(time.Time{})
			return
		}
		*(*types.ZeroNullJsonTime)(dst) = types.ZeroNullJsonTime(*ps)
	})
	// ZeroNullJsonTime -> int64
	Set(tInt64, tZeroNullJsonTime, func(dst, src unsafe.Pointer) {
		*(*int64)(dst) = (*types.ZeroNullJsonTime)(src).ToTime().Unix()
	})
	// ZeroNullJsonTime -> *int64
	Set(tPInt64, tZeroNullJsonTime, func(dst, src unsafe.Pointer) {
		setInt64Ptr(dst, (*types.ZeroNullJsonTime)(src).ToTime().Unix())
	})
	// int64 -> ZeroNullJsonTime
	Set(tZeroNullJsonTime, tInt64, func(dst, src unsafe.Pointer) {
		*(*types.ZeroNullJsonTime)(dst) = types.ZeroNullJsonTime(time.Unix(*(*int64)(src), 0))
	})
	// *int64 -> ZeroNullJsonTime
	Set(tZeroNullJsonTime, tPInt64, func(dst, src unsafe.Pointer) {
		ps := *(**int64)(src)
		if ps == nil {
			*(*types.ZeroNullJsonTime)(dst) = types.ZeroNullJsonTime(time.Time{})
			return
		}
		*(*types.ZeroNullJsonTime)(dst) = types.ZeroNullJsonTime(time.Unix(*ps, 0))
	})
}

func registerRangeConversions() {
	tRangeJT := reflect.TypeOf(pgtype.Range[types.JsonTime]{})
	tPRangeJT := reflect.TypeOf((*pgtype.Range[types.JsonTime])(nil))
	tRangeInt4 := reflect.TypeOf(pgtype.Range[pgtype.Int4]{})
	tPRangeInt4 := reflect.TypeOf((*pgtype.Range[pgtype.Int4])(nil))

	// Range <-> *Range
	Set(tRangeJT, tPRangeJT, func(dst, src unsafe.Pointer) {
		ps := *(**pgtype.Range[types.JsonTime])(src)
		if ps == nil {
			*(*pgtype.Range[types.JsonTime])(dst) = pgtype.Range[types.JsonTime]{}
			return
		}
		*(*pgtype.Range[types.JsonTime])(dst) = *ps
	})
	Set(tPRangeJT, tRangeJT, func(dst, src unsafe.Pointer) {
		setRangeJTPtr(dst, *(*pgtype.Range[types.JsonTime])(src))
	})
	Set(tRangeInt4, tPRangeInt4, func(dst, src unsafe.Pointer) {
		ps := *(**pgtype.Range[pgtype.Int4])(src)
		if ps == nil {
			*(*pgtype.Range[pgtype.Int4])(dst) = pgtype.Range[pgtype.Int4]{}
			return
		}
		*(*pgtype.Range[pgtype.Int4])(dst) = *ps
	})
	Set(tPRangeInt4, tRangeInt4, func(dst, src unsafe.Pointer) {
		setRangeInt4Ptr(dst, *(*pgtype.Range[pgtype.Int4])(src))
	})
}

func registerMultirangeConversions() {
	tMRInt4 := reflect.TypeOf(pgtype.Multirange[pgtype.Range[pgtype.Int4]]{})
	tPMRInt4 := reflect.TypeOf((*pgtype.Multirange[pgtype.Range[pgtype.Int4]])(nil))
	tSliceRangeInt4 := reflect.TypeOf([]pgtype.Range[pgtype.Int4]{})
	tPSliceRangeInt4 := reflect.TypeOf((*[]pgtype.Range[pgtype.Int4])(nil))

	// Multirange <-> *Multirange
	Set(tMRInt4, tPMRInt4, func(dst, src unsafe.Pointer) {
		ps := *(**pgtype.Multirange[pgtype.Range[pgtype.Int4]])(src)
		if ps == nil {
			*(*pgtype.Multirange[pgtype.Range[pgtype.Int4]])(dst) = nil
			return
		}
		*(*pgtype.Multirange[pgtype.Range[pgtype.Int4]])(dst) = *ps
	})
	Set(tPMRInt4, tMRInt4, func(dst, src unsafe.Pointer) {
		setMultirangeInt4Ptr(dst, *(*pgtype.Multirange[pgtype.Range[pgtype.Int4]])(src))
	})
	// Multirange <-> []Range
	Set(tMRInt4, tSliceRangeInt4, func(dst, src unsafe.Pointer) {
		srcSlice := *(*[]pgtype.Range[pgtype.Int4])(src)
		mr := pgtype.Multirange[pgtype.Range[pgtype.Int4]](srcSlice)
		*(*pgtype.Multirange[pgtype.Range[pgtype.Int4]])(dst) = mr
	})
	Set(tSliceRangeInt4, tMRInt4, func(dst, src unsafe.Pointer) {
		mr := *(*pgtype.Multirange[pgtype.Range[pgtype.Int4]])(src)
		s := []pgtype.Range[pgtype.Int4](mr)
		*(*[]pgtype.Range[pgtype.Int4])(dst) = s
	})
	// *Multirange <-> *[]Range
	Set(tPMRInt4, tPSliceRangeInt4, func(dst, src unsafe.Pointer) {
		ps := *(**[]pgtype.Range[pgtype.Int4])(src)
		if ps == nil {
			*(**pgtype.Multirange[pgtype.Range[pgtype.Int4]])(dst) = nil
			return
		}
		mr := pgtype.Multirange[pgtype.Range[pgtype.Int4]](*ps)
		setMultirangeInt4Ptr(dst, mr)
	})
	Set(tPSliceRangeInt4, tPMRInt4, func(dst, src unsafe.Pointer) {
		ps := *(**pgtype.Multirange[pgtype.Range[pgtype.Int4]])(src)
		if ps == nil {
			*(**[]pgtype.Range[pgtype.Int4])(dst) = nil
			return
		}
		s := []pgtype.Range[pgtype.Int4](*ps)
		setSliceRangeInt4Ptr(dst, s)
	})
}

func registerDateConversions() {
	tDate := reflect.TypeOf(pgtype.Date{})
	tPDate := reflect.TypeOf((*pgtype.Date)(nil))
	tString := reflect.TypeOf("")
	tPString := reflect.TypeOf((*string)(nil))

	// pgtype.Date -> string (YYYY-MM-DD格式)
	Set(tString, tDate, func(dst, src unsafe.Pointer) {
		d := (*pgtype.Date)(src)
		if !d.Valid {
			*(*string)(dst) = ""
			return
		}
		*(*string)(dst) = d.Time.Format("2006-01-02")
	})

	// string -> pgtype.Date
	Set(tDate, tString, func(dst, src unsafe.Pointer) {
		s := *(*string)(src)
		if s == "" {
			*(*pgtype.Date)(dst) = pgtype.Date{Valid: false}
			return
		}
		t, err := time.Parse("2006-01-02", s)
		if err != nil {
			*(*pgtype.Date)(dst) = pgtype.Date{Valid: false}
			return
		}
		*(*pgtype.Date)(dst) = pgtype.Date{Time: t, Valid: true}
	})

	// pgtype.Date -> *string
	Set(tPString, tDate, func(dst, src unsafe.Pointer) {
		d := (*pgtype.Date)(src)
		if !d.Valid {
			*(**string)(dst) = nil
			return
		}
		s := d.Time.Format("2006-01-02")
		setStringPtr(dst, s)
	})

	// *string -> pgtype.Date
	Set(tDate, tPString, func(dst, src unsafe.Pointer) {
		ps := *(**string)(src)
		if ps == nil || *ps == "" {
			*(*pgtype.Date)(dst) = pgtype.Date{Valid: false}
			return
		}
		t, err := time.Parse("2006-01-02", *ps)
		if err != nil {
			*(*pgtype.Date)(dst) = pgtype.Date{Valid: false}
			return
		}
		*(*pgtype.Date)(dst) = pgtype.Date{Time: t, Valid: true}
	})

	// pgtype.Date <-> *pgtype.Date
	Set(tDate, tPDate, func(dst, src unsafe.Pointer) {
		ps := *(**pgtype.Date)(src)
		if ps == nil {
			*(*pgtype.Date)(dst) = pgtype.Date{Valid: false}
			return
		}
		*(*pgtype.Date)(dst) = *ps
	})
	Set(tPDate, tDate, func(dst, src unsafe.Pointer) {
		setDatePtr(dst, *(*pgtype.Date)(src))
	})

	// *pgtype.Date -> string
	Set(tString, tPDate, func(dst, src unsafe.Pointer) {
		pd := *(**pgtype.Date)(src)
		if pd == nil || !pd.Valid {
			*(*string)(dst) = ""
			return
		}
		*(*string)(dst) = pd.Time.Format("2006-01-02")
	})

	// string -> *pgtype.Date
	Set(tPDate, tString, func(dst, src unsafe.Pointer) {
		s := *(*string)(src)
		if s == "" {
			*(**pgtype.Date)(dst) = nil
			return
		}
		t, err := time.Parse("2006-01-02", s)
		if err != nil {
			*(**pgtype.Date)(dst) = nil
			return
		}
		d := pgtype.Date{Time: t, Valid: true}
		setDatePtr(dst, d)
	})

	// *pgtype.Date -> *string
	Set(tPString, tPDate, func(dst, src unsafe.Pointer) {
		pd := *(**pgtype.Date)(src)
		if pd == nil || !pd.Valid {
			*(**string)(dst) = nil
			return
		}
		s := pd.Time.Format("2006-01-02")
		setStringPtr(dst, s)
	})

	// *string -> *pgtype.Date
	Set(tPDate, tPString, func(dst, src unsafe.Pointer) {
		ps := *(**string)(src)
		if ps == nil || *ps == "" {
			*(**pgtype.Date)(dst) = nil
			return
		}
		t, err := time.Parse("2006-01-02", *ps)
		if err != nil {
			*(**pgtype.Date)(dst) = nil
			return
		}
		d := pgtype.Date{Time: t, Valid: true}
		setDatePtr(dst, d)
	})
}

func registerAnyJSONConversions() {
	tAny := reflect.TypeOf((*types.ANY)(nil)).Elem()
	tString := reflect.TypeOf("")
	tPString := reflect.TypeOf((*string)(nil))
	tBytes := reflect.TypeOf([]byte{})
	tMap := reflect.TypeOf(map[string]any{})
	tSlice := reflect.TypeOf([]any{})

	// any -> string
	Set(tString, tAny, func(dst, src unsafe.Pointer) {
		v := *(*types.ANY)(src)
		switch vv := v.(type) {
		case string:
			*(*string)(dst) = vv
		case []byte:
			*(*string)(dst) = string(vv)
		default:
			if b, err := json.Marshal(v); err == nil {
				*(*string)(dst) = string(b)
			} else {
				*(*string)(dst) = ""
			}
		}
	})
	// any -> *string
	Set(tPString, tAny, func(dst, src unsafe.Pointer) {
		v := *(*types.ANY)(src)
		switch vv := v.(type) {
		case string:
			setStringPtr(dst, vv)
		case []byte:
			setStringPtr(dst, string(vv))
		default:
			if b, err := json.Marshal(v); err == nil {
				setStringPtr(dst, string(b))
			} else {
				setStringPtr(dst, "")
			}
		}
	})
	// any -> []byte
	Set(tBytes, tAny, func(dst, src unsafe.Pointer) {
		v := *(*types.ANY)(src)
		switch vv := v.(type) {
		case []byte:
			*(*[]byte)(dst) = vv
		case string:
			*(*[]byte)(dst) = []byte(vv)
		default:
			if b, err := json.Marshal(v); err == nil {
				*(*[]byte)(dst) = b
			} else {
				*(*[]byte)(dst) = nil
			}
		}
	})
	// any -> map[string]any
	Set(tMap, tAny, func(dst, src unsafe.Pointer) {
		v := *(*types.ANY)(src)
		switch vv := v.(type) {
		case map[string]any:
			*(*map[string]any)(dst) = vv
		case map[string]string:
			m := make(map[string]any, len(vv))
			for k, val := range vv {
				m[k] = val
			}
			*(*map[string]any)(dst) = m
		case []byte:
			var m map[string]any
			if err := json.Unmarshal(vv, &m); err == nil {
				*(*map[string]any)(dst) = m
			} else {
				*(*map[string]any)(dst) = nil
			}
		case string:
			var m map[string]any
			if err := json.Unmarshal([]byte(vv), &m); err == nil {
				*(*map[string]any)(dst) = m
			} else {
				*(*map[string]any)(dst) = nil
			}
		default:
			b, err := json.Marshal(v)
			if err != nil {
				*(*map[string]any)(dst) = nil
				return
			}
			var m map[string]any
			if err := json.Unmarshal(b, &m); err == nil {
				*(*map[string]any)(dst) = m
			} else {
				*(*map[string]any)(dst) = nil
			}
		}
	})
	// any -> []any
	Set(tSlice, tAny, func(dst, src unsafe.Pointer) {
		v := *(*types.ANY)(src)
		switch vv := v.(type) {
		case []any:
			*(*[]any)(dst) = vv
		case []string:
			arr := make([]any, len(vv))
			for i, val := range vv {
				arr[i] = val
			}
			*(*[]any)(dst) = arr
		case []byte:
			var arr []any
			if err := json.Unmarshal(vv, &arr); err == nil {
				*(*[]any)(dst) = arr
			} else {
				*(*[]any)(dst) = nil
			}
		case string:
			var arr []any
			if err := json.Unmarshal([]byte(vv), &arr); err == nil {
				*(*[]any)(dst) = arr
			} else {
				*(*[]any)(dst) = nil
			}
		default:
			b, err := json.Marshal(v)
			if err != nil {
				*(*[]any)(dst) = nil
				return
			}
			var arr []any
			if err := json.Unmarshal(b, &arr); err == nil {
				*(*[]any)(dst) = arr
			} else {
				*(*[]any)(dst) = nil
			}
		}
	})
}

func setStringPtr(dst unsafe.Pointer, v string) {
	p := (**string)(dst)
	if *p == nil {
		*p = &v
		return
	}
	**p = v
}

func setInt64Ptr(dst unsafe.Pointer, v int64) {
	p := (**int64)(dst)
	if *p == nil {
		*p = &v
		return
	}
	**p = v
}

func setInt32Ptr(dst unsafe.Pointer, v int32) {
	p := (**int32)(dst)
	if *p == nil {
		*p = &v
		return
	}
	**p = v
}

func setInt16Ptr(dst unsafe.Pointer, v int16) {
	p := (**int16)(dst)
	if *p == nil {
		*p = &v
		return
	}
	**p = v
}

func setFloat64Ptr(dst unsafe.Pointer, v float64) {
	p := (**float64)(dst)
	if *p == nil {
		*p = &v
		return
	}
	**p = v
}

func setTimePtr(dst unsafe.Pointer, v time.Time) {
	p := (**time.Time)(dst)
	if *p == nil {
		*p = &v
		return
	}
	**p = v
}

func setMapStringPtr(dst unsafe.Pointer, v map[string]string) {
	p := (**map[string]string)(dst)
	if *p == nil {
		*p = &v
		return
	}
	**p = v
}

func setMapPtrStringPtr(dst unsafe.Pointer, v map[string]*string) {
	p := (**map[string]*string)(dst)
	if *p == nil {
		*p = &v
		return
	}
	**p = v
}

func setRangeJTPtr(dst unsafe.Pointer, v pgtype.Range[types.JsonTime]) {
	p := (**pgtype.Range[types.JsonTime])(dst)
	if *p == nil {
		*p = &v
		return
	}
	**p = v
}

func setRangeInt4Ptr(dst unsafe.Pointer, v pgtype.Range[pgtype.Int4]) {
	p := (**pgtype.Range[pgtype.Int4])(dst)
	if *p == nil {
		*p = &v
		return
	}
	**p = v
}

func setMultirangeInt4Ptr(dst unsafe.Pointer, v pgtype.Multirange[pgtype.Range[pgtype.Int4]]) {
	p := (**pgtype.Multirange[pgtype.Range[pgtype.Int4]])(dst)
	if *p == nil {
		*p = &v
		return
	}
	**p = v
}

func setSliceRangeInt4Ptr(dst unsafe.Pointer, v []pgtype.Range[pgtype.Int4]) {
	p := (**[]pgtype.Range[pgtype.Int4])(dst)
	if *p == nil {
		*p = &v
		return
	}
	**p = v
}

func setDatePtr(dst unsafe.Pointer, v pgtype.Date) {
	p := (**pgtype.Date)(dst)
	if *p == nil {
		*p = &v
		return
	}
	**p = v
}

// registerStructpbConversions registers conversion functions between structpb.Struct/Value and types.ANY
func registerStructpbConversions() {
	tStructpb := reflect.TypeOf((*structpb.Struct)(nil))
	tValue := reflect.TypeOf((*structpb.Value)(nil))
	tANY := reflect.TypeOf((*types.ANY)(nil)).Elem() // types.ANY is 'any' type

	// *structpb.Struct -> types.ANY
	Set(tANY, tStructpb, func(dst, src unsafe.Pointer) {
		ps := *(**structpb.Struct)(src)
		if ps == nil {
			// Set destination to nil
			*(*types.ANY)(dst) = nil
			return
		}
		// Convert structpb.Struct to map[string]any
		*(*types.ANY)(dst) = ps.AsMap()
	})

	// types.ANY -> *structpb.Struct
	Set(tStructpb, tANY, func(dst, src unsafe.Pointer) {
		srcAny := *(*types.ANY)(src)
		if srcAny == nil {
			// Set destination to nil
			*(**structpb.Struct)(dst) = nil
			return
		}

		// Try to convert types.ANY to map[string]interface{}
		srcMap, ok := srcAny.(map[string]interface{})
		if !ok {
			// If it's not a map, set to nil
			*(**structpb.Struct)(dst) = nil
			return
		}

		s, err := structpb.NewStruct(srcMap)
		if err != nil {
			// If conversion fails, set to nil
			*(**structpb.Struct)(dst) = nil
			return
		}
		*(**structpb.Struct)(dst) = s
	})

	// *structpb.Value -> types.ANY
	Set(tANY, tValue, func(dst, src unsafe.Pointer) {
		pv := *(**structpb.Value)(src)
		if pv == nil {
			// Set destination to nil
			*(*types.ANY)(dst) = nil
			return
		}
		// Convert structpb.Value to interface{}
		*(*types.ANY)(dst) = pv.AsInterface()
	})

	// types.ANY -> *structpb.Value
	Set(tValue, tANY, func(dst, src unsafe.Pointer) {
		srcAny := *(*types.ANY)(src)
		if srcAny == nil {
			// Set destination to nil
			*(**structpb.Value)(dst) = nil
			return
		}

		// Convert any value to structpb.Value
		v, err := structpb.NewValue(srcAny)
		if err != nil {
			// If conversion fails, set to nil
			*(**structpb.Value)(dst) = nil
			return
		}
		*(**structpb.Value)(dst) = v
	})
}
