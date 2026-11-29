package types

import (
	"bytes"
	"database/sql/driver"
	"encoding/hex"
	"errors"
	"github.com/cridenour/go-postgis"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// 摘要:
// 本文件缝合了 https://github.com/twpayne/pgx-geos/blob/master/geom.go （提供 pgtype.Codec ）
// 和 https://github.com/cridenour/go-postgis （提供geometry类型）

// GeometryCodec 为 [*github.com/twpayne/go-geos.Geom] 类型实现了 [github.com/jackc/pgx/v5/pgtype.Codec]
type GeometryCodec struct {
}

// geometryBinaryEncodePlan 为 [*github.com/twpayne/go-geos.Geom] 类型
// 以二进制格式实现了 [github.com/jackc/pgx/v5/pgtype.EncodePlan]
type geometryBinaryEncodePlan struct{}

// geometryTextEncodePlan 为 [*github.com/twpayne/go-geos.Geom] 类型
// 以文本格式实现了 [github.com/jackc/pgx/v5/pgtype.EncodePlan]
type geometryTextEncodePlan struct{}

// geometryBinaryScanPlan 为 [*github.com/twpayne/go-geos.Geom] 类型
// 以二进制格式实现了 [github.com/jackc/pgx/v5/pgtype.ScanPlan]
type geometryBinaryScanPlan struct {
}

// geometryTextScanPlan 为 [*github.com/twpayne/go-geos.Geom] 类型
// 以文本格式实现了 [github.com/jackc/pgx/v5/pgtype.ScanPlan]
type geometryTextScanPlan struct {
}

// FormatSupported 实现了 [github.com/jackc/pgx/v5/pgtype.Codec.FormatSupported]
func (c *GeometryCodec) FormatSupported(format int16) bool {
	switch format {
	case pgtype.BinaryFormatCode:
		return true
	case pgtype.TextFormatCode:
		return true
	default:
		return false
	}
}

// PreferredFormat 实现了 [github.com/jackc/pgx/v5/pgtype.Codec.PreferredFormat]
func (c *GeometryCodec) PreferredFormat() int16 {
	return pgtype.TextFormatCode
}

// PlanEncode 实现了 [github.com/jackc/pgx/v5/pgtype.Codec.PlanEncode]
func (c *GeometryCodec) PlanEncode(m *pgtype.Map, old uint32, format int16, value any) pgtype.EncodePlan {
	if _, ok := value.(postgis.Geometry); !ok {
		return nil
	}
	switch format {
	case pgtype.BinaryFormatCode:
		return geometryBinaryEncodePlan{}
	case pgtype.TextFormatCode:
		return geometryTextEncodePlan{}
	default:
		return nil
	}
}

// PlanScan 实现了 [github.com/jackc/pgx/v5/pgtype.Codec.PlanScan]
func (c *GeometryCodec) PlanScan(m *pgtype.Map, old uint32, format int16, target any) pgtype.ScanPlan {
	if _, ok := target.(postgis.Geometry); !ok {
		return nil
	}
	switch format {
	case pgx.BinaryFormatCode:
		return geometryBinaryScanPlan{}
	case pgx.TextFormatCode:
		return geometryTextScanPlan{}
	default:
		return nil
	}
}

// DecodeDatabaseSQLValue 实现了 [github.com/jackc/pgx/v5/pgtype.Codec.DecodeDatabaseSQLValue]
func (c *GeometryCodec) DecodeDatabaseSQLValue(m *pgtype.Map, oid uint32, format int16, src []byte) (driver.Value, error) {
	switch format {
	case pgtype.BinaryFormatCode:
		src = []byte(hex.EncodeToString(src))
		fallthrough
	case pgtype.TextFormatCode:
		return src, nil
	default:
		return nil, errors.ErrUnsupported
	}
}

// DecodeValue 实现了 [github.com/jackc/pgx/v5/pgtype.Codec.DecodeValue]
func (c *GeometryCodec) DecodeValue(m *pgtype.Map, oid uint32, format int16, src []byte) (any, error) {
	switch format {
	case pgtype.BinaryFormatCode:
		src = []byte(hex.EncodeToString(src))
		fallthrough
	case pgtype.TextFormatCode:
		return src, nil
	default:
		return nil, errors.ErrUnsupported
	}
}

// Encode 实现了 [github.com/jackc/pgx/v5/pgtype.EncodePlan.Encode]
func (p geometryBinaryEncodePlan) Encode(value any, buf []byte) (newBuf []byte, err error) {
	geom, ok := value.(postgis.Geometry)
	if !ok {
		return buf, errors.ErrUnsupported
	}
	wkb := bytes.NewBuffer(nil)
	err = geom.Write(wkb)
	if err != nil {
		return buf, err
	}
	return append(buf, wkb.Bytes()...), nil
}

// Encode 实现了 [github.com/jackc/pgx/v5/pgtype.EncodePlan.Encode]
func (p geometryTextEncodePlan) Encode(value any, buf []byte) (newBuf []byte, err error) {
	geom, ok := value.(postgis.Geometry)
	if !ok {
		return buf, errors.ErrUnsupported
	}
	wkb := bytes.NewBuffer(nil)
	err = geom.Write(wkb)
	if err != nil {
		return buf, err
	}
	return append(buf, []byte(hex.EncodeToString(wkb.Bytes()))...), nil
}

// Scan 实现了 [github.com/jackc/pgx/v5/pgtype.ScanPlan.Scan]
func (p geometryBinaryScanPlan) Scan(src []byte, target any) error {
	geom, ok := target.(postgis.Geometry)
	if !ok {
		return errors.ErrUnsupported
	}
	if len(src) == 0 {
		geom = nil
		return nil
	}
	if geom == nil {
		var point postgis.PointS
		geom = &point
	}
	return geom.Scan([]byte(hex.EncodeToString(src)))
}

// Scan 实现了 [github.com/jackc/pgx/v5/pgtype.ScanPlan.Scan]
func (p geometryTextScanPlan) Scan(src []byte, target any) error {
	geom, ok := target.(postgis.Geometry)
	if !ok {
		return errors.ErrUnsupported
	}
	if len(src) == 0 {
		geom = nil
		return nil
	}
	if geom == nil {
		var point postgis.PointS
		geom = &point
	}
	return geom.Scan(src)
}
