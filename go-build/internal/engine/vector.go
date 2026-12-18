package engine

import (
	"math"
	"regexp"
	"strconv"
	"strings"
)

// mat is a 2D affine matrix (a,b,c,d,e,f): x' = a*x + c*y + e, y' = b*x + d*y + f.
type mat [6]float64

var matIdentity = mat{1, 0, 0, 1, 0, 0}

func matMul(m1, m2 mat) mat {
	a1, b1, c1, d1, e1, f1 := m1[0], m1[1], m1[2], m1[3], m1[4], m1[5]
	a2, b2, c2, d2, e2, f2 := m2[0], m2[1], m2[2], m2[3], m2[4], m2[5]
	return mat{
		a1*a2 + c1*b2, b1*a2 + d1*b2,
		a1*c2 + c1*d2, b1*c2 + d1*d2,
		a1*e2 + c1*f2 + e1, b1*e2 + d1*f2 + f1,
	}
}

func matApply(m mat, pts polygon) polygon {
	out := make(polygon, len(pts))
	for i, p := range pts {
		out[i] = point{m[0]*p.x + m[2]*p.y + m[4], m[1]*p.x + m[3]*p.y + m[5]}
	}
	return out
}

// vec matrix (<group> transform): translate(pivot+t) . rotate . scale . translate(-pivot)
func vecMatrix(attrs map[string]string, parent *mat) mat {
	px := numAttr(attrs, "pivotX", 0)
	py := numAttr(attrs, "pivotY", 0)
	tx := numAttr(attrs, "translateX", 0)
	ty := numAttr(attrs, "translateY", 0)
	sx := numAttr(attrs, "scaleX", 1.0)
	sy := numAttr(attrs, "scaleY", 1.0)
	rot := numAttr(attrs, "rotation", 0) * math.Pi / 180.0
	cosR, sinR := math.Cos(rot), math.Sin(rot)
	a, b := cosR*sx, sinR*sx
	c, d := -sinR*sy, cosR*sy
	e := px + tx - (a*px + c*py)
	f := py + ty - (b*px + d*py)
	m := mat{a, b, c, d, e, f}
	if parent == nil {
		return m
	}
	return matMul(*parent, m)
}

var numPrefixRe = regexp.MustCompile(`^[-+]?(?:\d*\.\d+|\d+)(?:[eE][-+]?\d+)?`)

// parseNum parses a leading float ("432", "432.0", "24dp"); returns default when absent.
func parseLeadingFloat(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	m := numPrefixRe.FindString(s)
	if m == "" {
		return 0, false
	}
	v, err := strconv.ParseFloat(m, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

func numAttr(attrs map[string]string, key string, def float64) float64 {
	v, ok := attrs[key]
	if !ok {
		return def
	}
	if f, ok2 := parseLeadingFloat(v); ok2 {
		return f
	}
	return def
}

func numOpt(attrs map[string]string, key string) (float64, bool) {
	v, ok := attrs[key]
	if !ok {
		return 0, false
	}
	return parseLeadingFloat(v)
}

var vecTokenRe = regexp.MustCompile(`([MmLlHhVvCcSsQqTtAaZz])|([-+]?(?:\d*\.\d+|\d+)(?:[eE][-+]?\d+)?)`)

var numListRe = regexp.MustCompile(`[-+]?(?:\d*\.\d+|\d+)(?:[eE][-+]?\d+)?`)

func splitNums(s string) []float64 {
	ms := numListRe.FindAllString(s, -1)
	out := make([]float64, 0, len(ms))
	for _, m := range ms {
		v, err := strconv.ParseFloat(m, 64)
		if err != nil {
			continue
		}
		out = append(out, v)
	}
	return out
}

func vecArc(pts *polygon, cur, end point, rx, ry, rot float64, large, sweep bool, steps int) {
	x1, y1 := cur.x, cur.y
	x2, y2 := end.x, end.y
	rx, ry = math.Abs(rx), math.Abs(ry)
	if rx == 0 || ry == 0 || (x1 == x2 && y1 == y2) {
		*pts = append(*pts, point{x2, y2})
		return
	}
	phi := rot * math.Pi / 180.0
	cosP, sinP := math.Cos(phi), math.Sin(phi)
	dx2, dy2 := (x1-x2)/2.0, (y1-y2)/2.0
	x1p := cosP*dx2 + sinP*dy2
	y1p := -sinP*dx2 + cosP*dy2
	lam := (x1p*x1p)/(rx*rx) + (y1p*y1p)/(ry*ry)
	if lam > 1 {
		s := math.Sqrt(lam)
		rx *= s
		ry *= s
	}
	numer := rx*rx*ry*ry - rx*rx*y1p*y1p - ry*ry*x1p*x1p
	den := rx*rx*y1p*y1p + ry*ry*x1p*x1p
	coef := 0.0
	if den != 0 {
		coef = math.Sqrt(math.Max(0, numer/den))
	}
	if large == sweep {
		coef = -coef
	}
	cxp := coef * rx * y1p / ry
	cyp := -coef * ry * x1p / rx
	cx := cosP*cxp - sinP*cyp + (x1+x2)/2.0
	cy := sinP*cxp + cosP*cyp + (y1+y2)/2.0

	angle := func(ux, uy, vx, vy float64) float64 {
		dot := ux*vx + uy*vy
		norm := math.Hypot(ux, uy) * math.Hypot(vx, vy)
		if norm == 0 {
			return 0
		}
		a := math.Acos(clampF(dot/norm, -1, 1))
		if ux*vy-uy*vx < 0 {
			return -a
		}
		return a
	}
	theta1 := angle(1, 0, (x1p-cxp)/rx, (y1p-cyp)/ry)
	dtheta := angle((x1p-cxp)/rx, (y1p-cyp)/ry, (-x1p-cxp)/rx, (-y1p-cyp)/ry)
	if !sweep && dtheta > 0 {
		dtheta -= 2 * math.Pi
	} else if sweep && dtheta < 0 {
		dtheta += 2 * math.Pi
	}
	for i := 1; i <= steps; i++ {
		th := theta1 + dtheta*float64(i)/float64(steps)
		px := cx + rx*math.Cos(th)*cosP - ry*math.Sin(th)*sinP
		py := cy + rx*math.Cos(th)*sinP + ry*math.Sin(th)*cosP
		*pts = append(*pts, point{px, py})
	}
}

var svgCmdRe = regexp.MustCompile(`([MmLlHhVvCcSsQqTtAaZz])|([-+]?(?:\d*\.\d+|\d+)(?:[eE][-+]?\d+)?)`)

// parsePathData converts an SVG/VectorDrawable pathData string into polylines.
func parsePathData(text string, steps int) []polygon {
	type tok struct {
		cmd string
		num float64
	}
	raw := svgCmdRe.FindAllStringSubmatch(text, -1)
	toks := make([]tok, 0, len(raw))
	for _, m := range raw {
		if m[1] != "" {
			toks = append(toks, tok{cmd: m[1]})
		} else {
			v, err := strconv.ParseFloat(m[2], 64)
			if err != nil {
				continue
			}
			toks = append(toks, tok{num: v})
		}
	}
	total := len(toks)
	i := 0
	var subpaths []polygon
	var pts polygon
	cur := point{0, 0}
	subStart := point{0, 0}
	var prevCtrl point
	hasPrevCtrl := false
	prevCmd := ""
	cmd := ""

	take := func(k int) ([]float64, bool) {
		if i+k > total {
			return nil, false
		}
		vals := make([]float64, 0, k)
		for j := 0; j < k; j++ {
			if toks[i].cmd != "" {
				return nil, false
			}
			vals = append(vals, toks[i].num)
			i++
		}
		return vals, true
	}

	for i < total {
		if toks[i].cmd != "" {
			cmd = toks[i].cmd
			i++
		}
		if cmd == "" {
			break
		}
		rel := cmd >= "a" && cmd <= "z"
		c := strings.ToUpper(cmd)
		switch c {
		case "Z":
			if len(pts) >= 2 {
				pts = append(pts, subStart)
				subpaths = append(subpaths, pts)
			}
			pts = nil
			cur = subStart
			prevCmd, hasPrevCtrl, cmd = c, false, ""
		case "M":
			v, ok := take(2)
			if !ok {
				i = total
				break
			}
			x, y := v[0], v[1]
			if rel {
				x += cur.x
				y += cur.y
			}
			if len(pts) >= 2 {
				subpaths = append(subpaths, pts)
			}
			pts = polygon{{x, y}}
			cur = point{x, y}
			subStart = cur
			hasPrevCtrl = false
			if rel {
				cmd = "l"
			} else {
				cmd = "L"
			}
		case "L":
			v, ok := take(2)
			if !ok {
				i = total
				break
			}
			x, y := v[0], v[1]
			if rel {
				x += cur.x
				y += cur.y
			}
			pts = append(pts, point{x, y})
			cur = point{x, y}
			hasPrevCtrl = false
		case "H":
			v, ok := take(1)
			if !ok {
				i = total
				break
			}
			x := v[0]
			if rel {
				x += cur.x
			}
			pts = append(pts, point{x, cur.y})
			cur = point{x, cur.y}
			hasPrevCtrl = false
		case "V":
			v, ok := take(1)
			if !ok {
				i = total
				break
			}
			y := v[0]
			if rel {
				y += cur.y
			}
			pts = append(pts, point{cur.x, y})
			cur = point{cur.x, y}
			hasPrevCtrl = false
		case "C", "S":
			var x1, y1, x2, y2, x, y float64
			var ctrl1 point
			if c == "C" {
				v, ok := take(6)
				if !ok {
					i = total
					break
				}
				x1, y1, x2, y2, x, y = v[0], v[1], v[2], v[3], v[4], v[5]
				if rel {
					x1 += cur.x
					y1 += cur.y
					x2 += cur.x
					y2 += cur.y
					x += cur.x
					y += cur.y
				}
				ctrl1 = point{x1, y1}
			} else {
				v, ok := take(4)
				if !ok {
					i = total
					break
				}
				x2, y2, x, y = v[0], v[1], v[2], v[3]
				if rel {
					x2 += cur.x
					y2 += cur.y
					x += cur.x
					y += cur.y
				}
				if (prevCmd == "C" || prevCmd == "S") && hasPrevCtrl {
					ctrl1 = point{2*cur.x - prevCtrl.x, 2*cur.y - prevCtrl.y}
				} else {
					ctrl1 = cur
				}
			}
			for s := 1; s <= steps; s++ {
				t := float64(s) / float64(steps)
				mt := 1 - t
				px := mt*mt*mt*cur.x + 3*mt*mt*t*ctrl1.x + 3*mt*t*t*x2 + t*t*t*x
				py := mt*mt*mt*cur.y + 3*mt*mt*t*ctrl1.y + 3*mt*t*t*y2 + t*t*t*y
				pts = append(pts, point{px, py})
			}
			prevCtrl = point{x2, y2}
			hasPrevCtrl = true
			cur = point{x, y}
		case "Q", "T":
			var ctrl, end point
			var x1, y1 float64
			if c == "Q" {
				v, ok := take(4)
				if !ok {
					i = total
					break
				}
				x1, y1, end.x, end.y = v[0], v[1], v[2], v[3]
				if rel {
					x1 += cur.x
					y1 += cur.y
					end.x += cur.x
					end.y += cur.y
				}
				ctrl = point{x1, y1}
			} else {
				v, ok := take(2)
				if !ok {
					i = total
					break
				}
				end = point{v[0], v[1]}
				if rel {
					end.x += cur.x
					end.y += cur.y
				}
				if (prevCmd == "Q" || prevCmd == "T") && hasPrevCtrl {
					ctrl = point{2*cur.x - prevCtrl.x, 2*cur.y - prevCtrl.y}
				} else {
					ctrl = cur
				}
			}
			for s := 1; s <= steps; s++ {
				t := float64(s) / float64(steps)
				mt := 1 - t
				pts = append(pts, point{
					mt*mt*cur.x + 2*mt*t*ctrl.x + t*t*end.x,
					mt*mt*cur.y + 2*mt*t*ctrl.y + t*t*end.y,
				})
			}
			prevCtrl = ctrl
			hasPrevCtrl = true
			cur = end
		case "A":
			v, ok := take(7)
			if !ok {
				i = total
				break
			}
			rx, ry, rot, large, sweep, x, y := v[0], v[1], v[2], v[3], v[4], v[5], v[6]
			if rel {
				x += cur.x
				y += cur.y
			}
			vecArc(&pts, cur, point{x, y}, rx, ry, rot, large != 0, sweep != 0, 20)
			cur = point{x, y}
			hasPrevCtrl = false
		default:
			i = total
		}
		prevCmd = c
	}
	if len(pts) >= 2 {
		subpaths = append(subpaths, pts)
	}
	return subpaths
}
