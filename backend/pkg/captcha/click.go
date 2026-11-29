package captcha

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	mrand "math/rand/v2"
	"strconv"
	"strings"
)

// 点选题：画若干个几何图形，要求用户点出所有与提示相同种类的图形。
// 不依赖字体，纯 image 包绘制，任何环境都能出题。
//
// 答案格式（存 Store）："x,y;x,y" —— 每个目标图形的中心坐标；
// 客户端提交格式相同（题面像素坐标），要求点击数与目标数一致且一一命中。

type shapeKind int

const (
	shapeCircle shapeKind = iota
	shapeSquare
	shapeTriangle
	shapeDiamond
	shapeStar
	shapeCross
	shapeHexagon
	shapeKindCount
)

var shapeNames = [shapeKindCount]string{"圆形", "正方形", "三角形", "菱形", "五角星", "十字", "六边形"}

// 命中半径：图形半径 ~18px，留些手抖余量。
const clickHitRadius = 24.0

type shape struct {
	kind  shapeKind
	cx    float64
	cy    float64
	r     float64
	rot   float64
	color color.RGBA
}

// inside 判断点 (x,y) 是否落在图形内（先反向旋转到图形自身坐标系）。
func (s *shape) inside(x, y float64) bool {
	dx, dy := x-s.cx, y-s.cy
	if s.rot != 0 {
		c, sn := math.Cos(-s.rot), math.Sin(-s.rot)
		dx, dy = dx*c-dy*sn, dx*sn+dy*c
	}
	r := s.r
	switch s.kind {
	case shapeCircle:
		return dx*dx+dy*dy <= r*r
	case shapeSquare:
		return math.Abs(dx) <= r*0.85 && math.Abs(dy) <= r*0.85
	case shapeDiamond:
		return math.Abs(dx)+math.Abs(dy) <= r
	case shapeCross:
		return (math.Abs(dx) <= r*0.32 && math.Abs(dy) <= r) || (math.Abs(dy) <= r*0.32 && math.Abs(dx) <= r)
	case shapeTriangle:
		return pointInPolygon(dx, dy, regularPolygon(3, r, -math.Pi/2))
	case shapeHexagon:
		return pointInPolygon(dx, dy, regularPolygon(6, r, 0))
	case shapeStar:
		return pointInPolygon(dx, dy, starPolygon(r, r*0.45))
	}
	return false
}

func regularPolygon(n int, r, phase float64) [][2]float64 {
	pts := make([][2]float64, n)
	for i := 0; i < n; i++ {
		a := phase + 2*math.Pi*float64(i)/float64(n)
		pts[i] = [2]float64{r * math.Cos(a), r * math.Sin(a)}
	}
	return pts
}

func starPolygon(outer, inner float64) [][2]float64 {
	pts := make([][2]float64, 10)
	for i := 0; i < 10; i++ {
		a := -math.Pi/2 + math.Pi*float64(i)/5
		r := outer
		if i%2 == 1 {
			r = inner
		}
		pts[i] = [2]float64{r * math.Cos(a), r * math.Sin(a)}
	}
	return pts
}

// pointInPolygon 射线法。
func pointInPolygon(x, y float64, poly [][2]float64) bool {
	in := false
	n := len(poly)
	for i, j := 0, n-1; i < n; j, i = i, i+1 {
		xi, yi := poly[i][0], poly[i][1]
		xj, yj := poly[j][0], poly[j][1]
		if (yi > y) != (yj > y) && x < (xj-xi)*(y-yi)/(yj-yi)+xi {
			in = !in
		}
	}
	return in
}

var palette = []color.RGBA{
	{0xe5, 0x39, 0x35, 0xff}, {0x1e, 0x88, 0xe5, 0xff}, {0x43, 0xa0, 0x47, 0xff},
	{0xfb, 0x8c, 0x00, 0xff}, {0x8e, 0x24, 0xaa, 0xff}, {0x00, 0x89, 0x7b, 0xff},
	{0x3e, 0x27, 0x23, 0xff}, {0xd8, 0x1b, 0x60, 0xff},
}

func randInt(n int) int { return mrand.IntN(n) }

// drawClick 出一道点选题。返回 题面、示例小图、题干、答案串。
func drawClick(width, height, noise int) (img, thumb, prompt, answer string, err error) {
	if width < 200 {
		width = 200
	}
	if height < 100 {
		height = 100
	}
	// 图形半径按画布高度取，保证小画布也放得下
	r := math.Min(20, float64(height)/5)
	total := 6 + randInt(3) // 6-8 个图形
	targetN := 2 + randInt(2)
	if targetN > total-2 {
		targetN = total - 2
	}
	target := shapeKind(randInt(int(shapeKindCount)))

	shapes := make([]shape, 0, total)
	// 随机不重叠摆放；失败重试有限次，实在放不下就少画一个干扰项
	place := func(k shapeKind) bool {
		for try := 0; try < 60; try++ {
			cx := r + 4 + mrand.Float64()*(float64(width)-2*r-8)
			cy := r + 4 + mrand.Float64()*(float64(height)-2*r-8)
			ok := true
			for _, s := range shapes {
				if math.Hypot(s.cx-cx, s.cy-cy) < 2.6*r {
					ok = false
					break
				}
			}
			if ok {
				shapes = append(shapes, shape{kind: k, cx: cx, cy: cy, r: r,
					rot: mrand.Float64() * 2 * math.Pi, color: palette[randInt(len(palette))]})
				return true
			}
		}
		return false
	}
	placed := 0
	for placed < targetN {
		if !place(target) {
			break
		}
		placed++
	}
	if placed == 0 {
		return "", "", "", "", fmt.Errorf("captcha: canvas too small for click challenge")
	}
	for i := placed; i < total; i++ {
		k := shapeKind(randInt(int(shapeKindCount) - 1))
		if k >= target {
			k++ // 跳过目标种类
		}
		place(k)
	}

	canvas := image.NewRGBA(image.Rect(0, 0, width, height))
	bg := color.RGBA{0xf4 + uint8(randInt(8)), 0xf6 + uint8(randInt(6)), 0xfa - uint8(randInt(8)), 0xff}
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			canvas.SetRGBA(x, y, bg)
		}
	}
	// 干扰：细线 + 噪点（噪点数量沿用配置，最少给一些）
	for i := 0; i < 4; i++ {
		drawLine(canvas, randInt(width), randInt(height), randInt(width), randInt(height),
			color.RGBA{0xb0, 0xb8, 0xc4, 0xff})
	}
	if noise < 30 {
		noise = 30
	}
	for i := 0; i < noise; i++ {
		c := palette[randInt(len(palette))]
		c.A = 0x90
		canvas.SetRGBA(randInt(width), randInt(height), c)
	}
	for i := range shapes {
		fillShape(canvas, &shapes[i])
	}

	// 示例小图：黑色目标图形，不带颜色——避免用户误以为要按颜色找
	tsz := 44
	th := image.NewRGBA(image.Rect(0, 0, tsz, tsz))
	for y := 0; y < tsz; y++ {
		for x := 0; x < tsz; x++ {
			th.SetRGBA(x, y, color.RGBA{0xff, 0xff, 0xff, 0xff})
		}
	}
	fillShape(th, &shape{kind: target, cx: float64(tsz) / 2, cy: float64(tsz) / 2, r: float64(tsz) * 0.4,
		color: color.RGBA{0x33, 0x33, 0x33, 0xff}})

	var parts []string
	for _, s := range shapes {
		if s.kind == target {
			parts = append(parts, fmt.Sprintf("%d,%d", int(math.Round(s.cx)), int(math.Round(s.cy))))
		}
	}
	prompt = fmt.Sprintf("请点击图中所有的「%s」（共 %d 个）", shapeNames[target], placed)
	return encodePNG(canvas), encodePNG(th), prompt, strings.Join(parts, ";"), nil
}

func fillShape(dst *image.RGBA, s *shape) {
	x0, x1 := int(s.cx-s.r-1), int(s.cx+s.r+1)
	y0, y1 := int(s.cy-s.r-1), int(s.cy+s.r+1)
	b := dst.Bounds()
	for y := max(y0, b.Min.Y); y <= min(y1, b.Max.Y-1); y++ {
		for x := max(x0, b.Min.X); x <= min(x1, b.Max.X-1); x++ {
			if s.inside(float64(x)+0.5, float64(y)+0.5) {
				dst.SetRGBA(x, y, s.color)
			}
		}
	}
}

func drawLine(dst *image.RGBA, x0, y0, x1, y1 int, c color.RGBA) {
	dx, dy := math.Abs(float64(x1-x0)), math.Abs(float64(y1-y0))
	steps := int(math.Max(dx, dy))
	if steps == 0 {
		return
	}
	for i := 0; i <= steps; i++ {
		t := float64(i) / float64(steps)
		dst.SetRGBA(int(float64(x0)+t*float64(x1-x0)), int(float64(y0)+t*float64(y1-y0)), c)
	}
}

func encodePNG(img image.Image) string {
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}

// parsePoints 解析 "x,y;x,y"。
func parsePoints(s string) ([][2]float64, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, false
	}
	var out [][2]float64
	for _, p := range strings.Split(s, ";") {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		xs, ys, ok := strings.Cut(p, ",")
		if !ok {
			return nil, false
		}
		x, err1 := strconv.ParseFloat(strings.TrimSpace(xs), 64)
		y, err2 := strconv.ParseFloat(strings.TrimSpace(ys), 64)
		if err1 != nil || err2 != nil {
			return nil, false
		}
		out = append(out, [2]float64{x, y})
		if len(out) > 16 {
			return nil, false
		}
	}
	return out, len(out) > 0
}

// verifyClick 点击数必须等于目标数，且每个目标都有且仅有一个点击落在命中半径内。
func verifyClick(want, got string) bool {
	targets, ok := parsePoints(want)
	if !ok {
		return false
	}
	clicks, ok := parsePoints(got)
	if !ok || len(clicks) != len(targets) {
		return false
	}
	used := make([]bool, len(clicks))
	for _, t := range targets {
		hit := false
		for i, c := range clicks {
			if used[i] {
				continue
			}
			if math.Hypot(c[0]-t[0], c[1]-t[1]) <= clickHitRadius {
				used[i] = true
				hit = true
				break
			}
		}
		if !hit {
			return false
		}
	}
	return true
}
