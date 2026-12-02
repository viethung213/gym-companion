package service

import (
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"sync"
	"unicode"

	"github.com/viethung213/gym-companion/internal/workout_execution/domain/vo"
)

var (
	errMissingKeypoint = errors.New("missing keypoint")
	errDivisionByZero  = errors.New("division by zero")
)

// FormulaContext carries per-frame runtime context for evaluating v2.0 formulas.
type FormulaContext struct {
	ConfThreshold float32
	BaselinesY    map[int]float64
	FacingDir     float64
	HasFacingDir  bool
}

// FormulaEngine compiles and safely evaluates v2.0 formula expressions from JSON rules.
type FormulaEngine struct {
	cache sync.Map // map[string]exprNode
}

// NewFormulaEngine constructs a new FormulaEngine with an isolated AST cache.
func NewFormulaEngine() *FormulaEngine {
	return &FormulaEngine{}
}

// Compile parses and validates a formula expression, caching the compiled AST.
func (e *FormulaEngine) Compile(formula string) error {
	_, err := e.getOrCompile(formula)
	return err
}

// Evaluate computes the numeric result of a v2.0 ComputeSpec against COCO-17 landmarks.
// It mirrors the Python FormulaEngine semantics: side_mode (best_conf, midpoint, min/max/avg/abs_diff/bilateral),
// mirror_joints, and fallback_joints.
func (e *FormulaEngine) Evaluate(
	landmarkMap map[int]vo.SkeletonPoint,
	spec vo.ComputeSpec,
	ctx *FormulaContext,
) (float64, bool) {
	formula := strings.TrimSpace(spec.Formula)
	if formula == "" {
		return 0, false
	}

	node, err := e.getOrCompile(formula)
	if err != nil {
		return 0, false
	}

	confThres := float32(0.25)
	if ctx != nil && ctx.ConfThreshold > 0 {
		confThres = ctx.ConfThreshold
	}

	localCtx := FormulaContext{
		ConfThreshold: confThres,
	}
	if ctx != nil {
		localCtx.BaselinesY = ctx.BaselinesY
		localCtx.FacingDir = ctx.FacingDir
		localCtx.HasFacingDir = ctx.HasFacingDir
	}
	if !localCtx.HasFacingDir {
		localCtx.FacingDir = ComputeFacingDir(landmarkMap, confThres)
		localCtx.HasFacingDir = true
	}

	mirrorMap := buildMirrorMap(spec)
	sideMode := strings.ToLower(strings.TrimSpace(spec.SideMode))

	evalWithMaps := func(extraMap map[int]int) (float64, bool) {
		if sideMode == "midpoint" && len(mirrorMap) > 0 {
			midMap := make(map[int]int, len(mirrorMap)+len(extraMap))
			for k, v := range mirrorMap {
				midMap[k] = v
			}
			if len(extraMap) > 0 && len(spec.FallbackMirrorJoints) > 0 {
				for orig, fb := range extraMap {
					if _, hasOrig := midMap[orig]; hasOrig {
						for pos, j := range spec.Joints {
							if j == orig && pos < len(spec.FallbackMirrorJoints) {
								midMap[fb] = spec.FallbackMirrorJoints[pos]
								break
							}
						}
					}
				}
			}
			val, _, ok := e.runOnce(node, landmarkMap, &localCtx, extraMap, midMap)
			return val, ok
		}

		switch sideMode {
		case "min", "max", "avg", "abs_diff", "bilateral":
			val, _, ok := e.runOnce(node, landmarkMap, &localCtx, extraMap, nil)
			return val, ok
		}

		if len(mirrorMap) == 0 {
			val, _, ok := e.runOnce(node, landmarkMap, &localCtx, extraMap, nil)
			return val, ok
		}

		// Default best_conf: evaluate left and right sides, pick the side with higher min confidence.
		valL, confL, okL := e.runOnce(node, landmarkMap, &localCtx, extraMap, nil)
		rMap := make(map[int]int, len(mirrorMap)+len(extraMap))
		for k, v := range mirrorMap {
			rMap[k] = v
		}
		for k, v := range extraMap {
			rMap[k] = v
		}
		valR, confR, okR := e.runOnce(node, landmarkMap, &localCtx, rMap, nil)
		if okL && (!okR || confL >= confR) {
			return valL, true
		}
		if okR {
			return valR, true
		}
		return 0, false
	}

	if val, ok := evalWithMaps(nil); ok {
		return val, true
	}

	if len(spec.FallbackJoints) > 0 && len(spec.Joints) > 0 {
		fbMap := make(map[int]int, len(spec.Joints))
		for i := 0; i < len(spec.Joints) && i < len(spec.FallbackJoints); i++ {
			if spec.Joints[i] != spec.FallbackJoints[i] {
				fbMap[spec.Joints[i]] = spec.FallbackJoints[i]
			}
		}
		if len(fbMap) > 0 {
			return evalWithMaps(fbMap)
		}
	}

	return 0, false
}

// ComputeFacingDir determines user horizontal facing direction (+1 right, -1 left)
// in a scale-invariant manner that works for both normalized [0,1] and pixel coordinates.
func ComputeFacingDir(landmarkMap map[int]vo.SkeletonPoint, confThres float32) float64 {
	midX := func(i1, i2 int) (float64, bool) {
		p1, ok1 := landmarkMap[i1]
		p2, ok2 := landmarkMap[i2]
		v1 := ok1 && p1.Visibility >= confThres
		v2 := ok2 && p2.Visibility >= confThres
		if v1 && v2 {
			return 0.5 * (float64(p1.X) + float64(p2.X)), true
		}
		if v1 {
			return float64(p1.X), true
		}
		if v2 {
			return float64(p2.X), true
		}
		return 0, false
	}

	torsoScale := estimateTorsoScale(landmarkMap, confThres)
	kneeEps := 0.05 * torsoScale
	if kneeEps < 1e-4 {
		kneeEps = 1e-4
	}
	noseEps := 0.03 * torsoScale
	if noseEps < 1e-4 {
		noseEps = 1e-4
	}

	knX, okKn := midX(13, 14)
	hpX, okHp := midX(11, 12)
	if okKn && okHp && math.Abs(knX-hpX) > kneeEps {
		if knX > hpX {
			return 1.0
		}
		return -1.0
	}

	nose, okNose := landmarkMap[0]
	shX, okSh := midX(5, 6)
	if okNose && nose.Visibility >= confThres && okSh && math.Abs(float64(nose.X)-shX) > noseEps {
		if float64(nose.X) > shX {
			return 1.0
		}
		return -1.0
	}

	return 1.0
}

func estimateTorsoScale(landmarkMap map[int]vo.SkeletonPoint, confThres float32) float64 {
	var sx, sy, hx, hy float64
	var hasS, hasH bool

	sL, okSL := landmarkMap[5]
	sR, okSR := landmarkMap[6]
	vSL := okSL && sL.Visibility >= confThres
	vSR := okSR && sR.Visibility >= confThres
	if vSL && vSR {
		sx, sy, hasS = 0.5*float64(sL.X+sR.X), 0.5*float64(sL.Y+sR.Y), true
	} else if vSL {
		sx, sy, hasS = float64(sL.X), float64(sL.Y), true
	} else if vSR {
		sx, sy, hasS = float64(sR.X), float64(sR.Y), true
	}

	hL, okHL := landmarkMap[11]
	hR, okHR := landmarkMap[12]
	vHL := okHL && hL.Visibility >= confThres
	vHR := okHR && hR.Visibility >= confThres
	if vHL && vHR {
		hx, hy, hasH = 0.5*float64(hL.X+hR.X), 0.5*float64(hL.Y+hR.Y), true
	} else if vHL {
		hx, hy, hasH = float64(hL.X), float64(hL.Y), true
	} else if vHR {
		hx, hy, hasH = float64(hR.X), float64(hR.Y), true
	}

	if hasS && hasH {
		return math.Hypot(sx-hx, sy-hy)
	}
	return 1.0
}

func buildMirrorMap(spec vo.ComputeSpec) map[int]int {
	mapping := make(map[int]int)
	addPair := func(left, right []int) {
		if len(left) == len(right) {
			for i := range left {
				mapping[left[i]] = right[i]
			}
		}
	}
	addPair(spec.Joints, spec.MirrorJoints)
	addPair(spec.JointsA, spec.MirrorJointsA)
	addPair(spec.JointsB, spec.MirrorJointsB)
	addPair(spec.RefJoints, spec.RefMirrorJoints)
	if spec.Joint != nil && spec.MirrorJoint != nil {
		mapping[*spec.Joint] = *spec.MirrorJoint
	}
	return mapping
}

func (e *FormulaEngine) getOrCompile(formula string) (exprNode, error) {
	if cached, ok := e.cache.Load(formula); ok {
		if node, okNode := cached.(exprNode); okNode {
			return node, nil
		}
	}
	tokens, err := tokenizeFormula(formula)
	if err != nil {
		return nil, fmt.Errorf("tokenize formula: %w", err)
	}
	p := &formulaParser{tokens: tokens}
	node, err := p.parseExpr()
	if err != nil {
		return nil, fmt.Errorf("parse formula: %w", err)
	}
	if p.peek().kind != tokEOF {
		return nil, fmt.Errorf("unexpected trailing token %q in formula", p.peek().text)
	}
	e.cache.Store(formula, node)
	return node, nil
}

func (e *FormulaEngine) runOnce(
	node exprNode,
	landmarkMap map[int]vo.SkeletonPoint,
	ctx *FormulaContext,
	indexMap map[int]int,
	midpointMap map[int]int,
) (float64, float32, bool) {
	env := &evalEnv{
		landmarks:   landmarkMap,
		confThres:   ctx.ConfThreshold,
		baselinesY:  ctx.BaselinesY,
		facingDir:   ctx.FacingDir,
		indexMap:    indexMap,
		midpointMap: midpointMap,
		minConf:     1.0,
	}

	val, err := node.eval(env)
	if err != nil || val.kind != valNumber {
		return 0, 0, false
	}
	if math.IsNaN(val.num) || math.IsInf(val.num, 0) {
		return 0, 0, false
	}
	return val.num, env.minConf, true
}

// --- Runtime values and environment ---

type vec2 struct {
	x float64
	y float64
}

type valKind int

const (
	valNumber valKind = iota + 1
	valVec2
	valBool
)

type exprVal struct {
	kind valKind
	num  float64
	vec  vec2
	b    bool
}

type evalEnv struct {
	landmarks   map[int]vo.SkeletonPoint
	confThres   float32
	baselinesY  map[int]float64
	facingDir   float64
	indexMap    map[int]int
	midpointMap map[int]int
	minConf     float32
}

func (env *evalEnv) getPoint(idx int) (vec2, error) {
	realIdx := idx
	if mapped, ok := env.indexMap[idx]; ok {
		realIdx = mapped
	}

	if mIdx, ok := env.midpointMap[realIdx]; ok {
		p1, ok1 := env.landmarks[realIdx]
		p2, ok2 := env.landmarks[mIdx]
		v1 := ok1 && p1.Visibility >= env.confThres
		v2 := ok2 && p2.Visibility >= env.confThres
		if v1 && v2 {
			c := 0.5 * (p1.Visibility + p2.Visibility)
			if c < env.minConf {
				env.minConf = c
			}
			return vec2{
				x: 0.5 * (float64(p1.X) + float64(p2.X)),
				y: 0.5 * (float64(p1.Y) + float64(p2.Y)),
			}, nil
		}
		if v1 {
			if p1.Visibility < env.minConf {
				env.minConf = p1.Visibility
			}
			return vec2{x: float64(p1.X), y: float64(p1.Y)}, nil
		}
		if v2 {
			if p2.Visibility < env.minConf {
				env.minConf = p2.Visibility
			}
			return vec2{x: float64(p2.X), y: float64(p2.Y)}, nil
		}
		return vec2{}, errMissingKeypoint
	}

	p, ok := env.landmarks[realIdx]
	if !ok || p.Visibility < env.confThres {
		return vec2{}, errMissingKeypoint
	}
	if p.Visibility < env.minConf {
		env.minConf = p.Visibility
	}
	return vec2{x: float64(p.X), y: float64(p.Y)}, nil
}

func (env *evalEnv) getBaselineY(idx int) (float64, error) {
	if len(env.baselinesY) == 0 {
		return 0, errMissingKeypoint
	}
	val, ok := env.baselinesY[idx]
	if !ok {
		return 0, errMissingKeypoint
	}
	return val, nil
}

// --- Lexer ---

type tokenKind int

const (
	tokEOF tokenKind = iota
	tokNumber
	tokIdent
	tokLParen
	tokRParen
	tokLBracket
	tokRBracket
	tokComma
	tokDot
	tokQuestion
	tokColon
	tokPlus
	tokMinus
	tokStar
	tokSlash
	tokLT
	tokLTE
	tokGT
	tokGTE
	tokEQ
	tokNEQ
)

type token struct {
	kind tokenKind
	text string
}

func tokenizeFormula(src string) ([]token, error) {
	var tokens []token
	i := 0
	n := len(src)

	for i < n {
		ch := src[i]
		if unicode.IsSpace(rune(ch)) {
			i++
			continue
		}

		// Number literal (including scientific notation like 1e-6)
		if (ch >= '0' && ch <= '9') || (ch == '.' && i+1 < n && src[i+1] >= '0' && src[i+1] <= '9') {
			start := i
			for i < n && ((src[i] >= '0' && src[i] <= '9') || src[i] == '.') {
				i++
			}
			if i < n && (src[i] == 'e' || src[i] == 'E') {
				i++
				if i < n && (src[i] == '+' || src[i] == '-') {
					i++
				}
				for i < n && src[i] >= '0' && src[i] <= '9' {
					i++
				}
			}
			tokens = append(tokens, token{kind: tokNumber, text: src[start:i]})
			continue
		}

		// Identifier
		if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || ch == '_' {
			start := i
			for i < n && ((src[i] >= 'a' && src[i] <= 'z') ||
				(src[i] >= 'A' && src[i] <= 'Z') ||
				(src[i] >= '0' && src[i] <= '9') ||
				src[i] == '_') {
				i++
			}
			tokens = append(tokens, token{kind: tokIdent, text: src[start:i]})
			continue
		}

		// Two-char comparison operators
		if i+1 < n {
			two := src[i : i+2]
			switch two {
			case "<=":
				tokens = append(tokens, token{kind: tokLTE, text: two})
				i += 2
				continue
			case ">=":
				tokens = append(tokens, token{kind: tokGTE, text: two})
				i += 2
				continue
			case "==":
				tokens = append(tokens, token{kind: tokEQ, text: two})
				i += 2
				continue
			case "!=":
				tokens = append(tokens, token{kind: tokNEQ, text: two})
				i += 2
				continue
			}
		}

		switch ch {
		case '(':
			tokens = append(tokens, token{kind: tokLParen, text: "("})
		case ')':
			tokens = append(tokens, token{kind: tokRParen, text: ")"})
		case '[':
			tokens = append(tokens, token{kind: tokLBracket, text: "["})
		case ']':
			tokens = append(tokens, token{kind: tokRBracket, text: "]"})
		case ',':
			tokens = append(tokens, token{kind: tokComma, text: ","})
		case '.':
			tokens = append(tokens, token{kind: tokDot, text: "."})
		case '?':
			tokens = append(tokens, token{kind: tokQuestion, text: "?"})
		case ':':
			tokens = append(tokens, token{kind: tokColon, text: ":"})
		case '+':
			tokens = append(tokens, token{kind: tokPlus, text: "+"})
		case '-':
			tokens = append(tokens, token{kind: tokMinus, text: "-"})
		case '*':
			tokens = append(tokens, token{kind: tokStar, text: "*"})
		case '/':
			tokens = append(tokens, token{kind: tokSlash, text: "/"})
		case '<':
			tokens = append(tokens, token{kind: tokLT, text: "<"})
		case '>':
			tokens = append(tokens, token{kind: tokGT, text: ">"})
		default:
			return nil, fmt.Errorf("unexpected character %q at position %d", ch, i)
		}
		i++
	}

	tokens = append(tokens, token{kind: tokEOF})
	return tokens, nil
}

// --- Parser & AST ---

type exprNode interface {
	eval(env *evalEnv) (exprVal, error)
}

type formulaParser struct {
	tokens []token
	pos    int
}

func (p *formulaParser) peek() token {
	if p.pos >= len(p.tokens) {
		return token{kind: tokEOF}
	}
	return p.tokens[p.pos]
}

func (p *formulaParser) next() token {
	t := p.peek()
	if p.pos < len(p.tokens) {
		p.pos++
	}
	return t
}

func (p *formulaParser) expect(kind tokenKind) (token, error) {
	t := p.next()
	if t.kind != kind {
		return token{}, fmt.Errorf("unexpected token %q", t.text)
	}
	return t, nil
}

func (p *formulaParser) parseExpr() (exprNode, error) {
	return p.parseTernary()
}

func (p *formulaParser) parseTernary() (exprNode, error) {
	cond, err := p.parseComparison()
	if err != nil {
		return nil, err
	}
	if p.peek().kind != tokQuestion {
		return cond, nil
	}
	p.next() // consume '?'
	trueExpr, err := p.parseExpr()
	if err != nil {
		return nil, err
	}
	if _, err := p.expect(tokColon); err != nil {
		return nil, err
	}
	falseExpr, err := p.parseExpr()
	if err != nil {
		return nil, err
	}
	return &ternaryNode{cond: cond, trueExpr: trueExpr, falseExpr: falseExpr}, nil
}

func (p *formulaParser) parseComparison() (exprNode, error) {
	left, err := p.parseAdditive()
	if err != nil {
		return nil, err
	}
	switch p.peek().kind {
	case tokLT, tokLTE, tokGT, tokGTE, tokEQ, tokNEQ:
		op := p.next().kind
		right, err := p.parseAdditive()
		if err != nil {
			return nil, err
		}
		return &compareNode{op: op, left: left, right: right}, nil
	default:
		return left, nil
	}
}

func (p *formulaParser) parseAdditive() (exprNode, error) {
	left, err := p.parseMultiplicative()
	if err != nil {
		return nil, err
	}
	for p.peek().kind == tokPlus || p.peek().kind == tokMinus {
		op := p.next().kind
		right, err := p.parseMultiplicative()
		if err != nil {
			return nil, err
		}
		left = &binaryNode{op: op, left: left, right: right}
	}
	return left, nil
}

func (p *formulaParser) parseMultiplicative() (exprNode, error) {
	left, err := p.parseUnary()
	if err != nil {
		return nil, err
	}
	for p.peek().kind == tokStar || p.peek().kind == tokSlash {
		op := p.next().kind
		right, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		left = &binaryNode{op: op, left: left, right: right}
	}
	return left, nil
}

func (p *formulaParser) parseUnary() (exprNode, error) {
	if p.peek().kind == tokMinus || p.peek().kind == tokPlus {
		op := p.next().kind
		operand, err := p.parseUnary()
		if err != nil {
			return nil, err
		}
		return &unaryNode{op: op, operand: operand}, nil
	}
	return p.parsePostfix()
}

func (p *formulaParser) parsePostfix() (exprNode, error) {
	node, err := p.parsePrimary()
	if err != nil {
		return nil, err
	}
	for {
		if p.peek().kind == tokDot {
			p.next()
			attr, err := p.expect(tokIdent)
			if err != nil {
				return nil, err
			}
			if attr.text != "x" && attr.text != "y" {
				return nil, fmt.Errorf("disallowed attribute %q", attr.text)
			}
			node = &attrNode{target: node, attr: attr.text}
			continue
		}
		break
	}
	return node, nil
}

func (p *formulaParser) parsePrimary() (exprNode, error) {
	t := p.peek()
	switch t.kind {
	case tokNumber:
		p.next()
		v, err := strconv.ParseFloat(t.text, 64)
		if err != nil {
			return nil, fmt.Errorf("invalid number %q: %w", t.text, err)
		}
		return &numberNode{val: v}, nil

	case tokLParen:
		p.next()
		inner, err := p.parseExpr()
		if err != nil {
			return nil, err
		}
		if _, err := p.expect(tokRParen); err != nil {
			return nil, err
		}
		return inner, nil

	case tokLBracket:
		// 2D vector literal: [x, y]
		p.next()
		xExpr, err := p.parseExpr()
		if err != nil {
			return nil, err
		}
		if _, err := p.expect(tokComma); err != nil {
			return nil, err
		}
		yExpr, err := p.parseExpr()
		if err != nil {
			return nil, err
		}
		if _, err := p.expect(tokRBracket); err != nil {
			return nil, err
		}
		return &vecLiteralNode{xExpr: xExpr, yExpr: yExpr}, nil

	case tokIdent:
		p.next()
		name := t.text
		// Function call: fn(arg1, ...)
		if p.peek().kind == tokLParen {
			p.next()
			var args []exprNode
			if p.peek().kind != tokRParen {
				for {
					arg, err := p.parseExpr()
					if err != nil {
						return nil, err
					}
					args = append(args, arg)
					if p.peek().kind != tokComma {
						break
					}
					p.next()
				}
			}
			if _, err := p.expect(tokRParen); err != nil {
				return nil, err
			}
			if !isAllowedFunc(name) {
				return nil, fmt.Errorf("disallowed function %q", name)
			}
			return &callNode{name: name, args: args}, nil
		}

		// Subscript: P[i] or baseline_y[i]
		if p.peek().kind == tokLBracket {
			p.next()
			idxExpr, err := p.parseExpr()
			if err != nil {
				return nil, err
			}
			if _, err := p.expect(tokRBracket); err != nil {
				return nil, err
			}
			if name != "P" && name != "baseline_y" {
				return nil, fmt.Errorf("disallowed subscript target %q", name)
			}
			return &subscriptNode{target: name, index: idxExpr}, nil
		}

		if name == "facing_dir" {
			return &identNode{name: name}, nil
		}
		return nil, fmt.Errorf("unknown identifier %q", name)

	default:
		return nil, fmt.Errorf("unexpected token %q", t.text)
	}
}

// --- AST Node Implementations ---

type numberNode struct {
	val float64
}

func (n *numberNode) eval(_ *evalEnv) (exprVal, error) {
	return exprVal{kind: valNumber, num: n.val}, nil
}

type identNode struct {
	name string
}

func (n *identNode) eval(env *evalEnv) (exprVal, error) {
	if n.name == "facing_dir" {
		return exprVal{kind: valNumber, num: env.facingDir}, nil
	}
	return exprVal{}, fmt.Errorf("unknown identifier %q", n.name)
}

type vecLiteralNode struct {
	xExpr exprNode
	yExpr exprNode
}

func (n *vecLiteralNode) eval(env *evalEnv) (exprVal, error) {
	xv, err := n.xExpr.eval(env)
	if err != nil || xv.kind != valNumber {
		return exprVal{}, fmt.Errorf("vector literal x must be numeric")
	}
	yv, err := n.yExpr.eval(env)
	if err != nil || yv.kind != valNumber {
		return exprVal{}, fmt.Errorf("vector literal y must be numeric")
	}
	return exprVal{kind: valVec2, vec: vec2{x: xv.num, y: yv.num}}, nil
}

type subscriptNode struct {
	target string
	index  exprNode
}

func (n *subscriptNode) eval(env *evalEnv) (exprVal, error) {
	iv, err := n.index.eval(env)
	if err != nil || iv.kind != valNumber {
		return exprVal{}, fmt.Errorf("subscript index must be numeric")
	}
	idx := int(math.Round(iv.num))
	switch n.target {
	case "P":
		pt, err := env.getPoint(idx)
		if err != nil {
			return exprVal{}, err
		}
		return exprVal{kind: valVec2, vec: pt}, nil
	case "baseline_y":
		by, err := env.getBaselineY(idx)
		if err != nil {
			return exprVal{}, err
		}
		return exprVal{kind: valNumber, num: by}, nil
	default:
		return exprVal{}, fmt.Errorf("unsupported subscript target %q", n.target)
	}
}

type attrNode struct {
	target exprNode
	attr   string
}

func (n *attrNode) eval(env *evalEnv) (exprVal, error) {
	v, err := n.target.eval(env)
	if err != nil {
		return exprVal{}, err
	}
	if v.kind != valVec2 {
		return exprVal{}, fmt.Errorf("attribute %q requires vec2", n.attr)
	}
	if n.attr == "x" {
		return exprVal{kind: valNumber, num: v.vec.x}, nil
	}
	return exprVal{kind: valNumber, num: v.vec.y}, nil
}

type unaryNode struct {
	op      tokenKind
	operand exprNode
}

func (n *unaryNode) eval(env *evalEnv) (exprVal, error) {
	v, err := n.operand.eval(env)
	if err != nil {
		return exprVal{}, err
	}
	if n.op == tokPlus {
		return v, nil
	}
	switch v.kind {
	case valNumber:
		return exprVal{kind: valNumber, num: -v.num}, nil
	case valVec2:
		return exprVal{kind: valVec2, vec: vec2{x: -v.vec.x, y: -v.vec.y}}, nil
	default:
		return exprVal{}, fmt.Errorf("unsupported unary operand")
	}
}

type binaryNode struct {
	op    tokenKind
	left  exprNode
	right exprNode
}

func (n *binaryNode) eval(env *evalEnv) (exprVal, error) {
	l, err := n.left.eval(env)
	if err != nil {
		return exprVal{}, err
	}
	r, err := n.right.eval(env)
	if err != nil {
		return exprVal{}, err
	}

	if l.kind == valVec2 && r.kind == valVec2 {
		switch n.op {
		case tokPlus:
			return exprVal{kind: valVec2, vec: vec2{x: l.vec.x + r.vec.x, y: l.vec.y + r.vec.y}}, nil
		case tokMinus:
			return exprVal{kind: valVec2, vec: vec2{x: l.vec.x - r.vec.x, y: l.vec.y - r.vec.y}}, nil
		default:
			return exprVal{}, fmt.Errorf("unsupported vector binary op")
		}
	}

	if l.kind != valNumber || r.kind != valNumber {
		return exprVal{}, fmt.Errorf("binary op requires numeric operands")
	}

	switch n.op {
	case tokPlus:
		return exprVal{kind: valNumber, num: l.num + r.num}, nil
	case tokMinus:
		return exprVal{kind: valNumber, num: l.num - r.num}, nil
	case tokStar:
		return exprVal{kind: valNumber, num: l.num * r.num}, nil
	case tokSlash:
		if math.Abs(r.num) < 1e-12 {
			return exprVal{}, errDivisionByZero
		}
		return exprVal{kind: valNumber, num: l.num / r.num}, nil
	default:
		return exprVal{}, fmt.Errorf("unsupported binary op")
	}
}

type compareNode struct {
	op    tokenKind
	left  exprNode
	right exprNode
}

func (n *compareNode) eval(env *evalEnv) (exprVal, error) {
	l, err := n.left.eval(env)
	if err != nil {
		return exprVal{}, err
	}
	r, err := n.right.eval(env)
	if err != nil {
		return exprVal{}, err
	}
	if l.kind != valNumber || r.kind != valNumber {
		return exprVal{}, fmt.Errorf("comparison requires numeric operands")
	}

	var res bool
	switch n.op {
	case tokLT:
		res = l.num < r.num
	case tokLTE:
		res = l.num <= r.num
	case tokGT:
		res = l.num > r.num
	case tokGTE:
		res = l.num >= r.num
	case tokEQ:
		res = l.num == r.num
	case tokNEQ:
		res = l.num != r.num
	}
	return exprVal{kind: valBool, b: res}, nil
}

type ternaryNode struct {
	cond      exprNode
	trueExpr  exprNode
	falseExpr exprNode
}

func (n *ternaryNode) eval(env *evalEnv) (exprVal, error) {
	cv, err := n.cond.eval(env)
	if err != nil {
		return exprVal{}, err
	}
	truthy := false
	switch cv.kind {
	case valBool:
		truthy = cv.b
	case valNumber:
		truthy = cv.num != 0
	}
	if truthy {
		return n.trueExpr.eval(env)
	}
	return n.falseExpr.eval(env)
}

type callNode struct {
	name string
	args []exprNode
}

func isAllowedFunc(name string) bool {
	switch name {
	case "dot", "norm", "acos", "asin", "atan2", "rad2deg",
		"clamp", "abs", "min", "max", "sqrt", "angle3p", "lerp_y":
		return true
	default:
		return false
	}
}

func (n *callNode) eval(env *evalEnv) (exprVal, error) {
	vals := make([]exprVal, len(n.args))
	for i, a := range n.args {
		v, err := a.eval(env)
		if err != nil {
			return exprVal{}, err
		}
		vals[i] = v
	}

	switch n.name {
	case "dot":
		if len(vals) != 2 || vals[0].kind != valVec2 || vals[1].kind != valVec2 {
			return exprVal{}, fmt.Errorf("dot requires 2 vec2 args")
		}
		return exprVal{kind: valNumber, num: vals[0].vec.x*vals[1].vec.x + vals[0].vec.y*vals[1].vec.y}, nil

	case "norm":
		if len(vals) != 1 || vals[0].kind != valVec2 {
			return exprVal{}, fmt.Errorf("norm requires 1 vec2 arg")
		}
		return exprVal{kind: valNumber, num: math.Hypot(vals[0].vec.x, vals[0].vec.y)}, nil

	case "acos":
		if len(vals) != 1 || vals[0].kind != valNumber {
			return exprVal{}, fmt.Errorf("acos requires 1 numeric arg")
		}
		return exprVal{kind: valNumber, num: math.Acos(vals[0].num)}, nil

	case "asin":
		if len(vals) != 1 || vals[0].kind != valNumber {
			return exprVal{}, fmt.Errorf("asin requires 1 numeric arg")
		}
		return exprVal{kind: valNumber, num: math.Asin(vals[0].num)}, nil

	case "atan2":
		if len(vals) != 2 || vals[0].kind != valNumber || vals[1].kind != valNumber {
			return exprVal{}, fmt.Errorf("atan2 requires 2 numeric args")
		}
		return exprVal{kind: valNumber, num: math.Atan2(vals[0].num, vals[1].num)}, nil

	case "rad2deg":
		if len(vals) != 1 || vals[0].kind != valNumber {
			return exprVal{}, fmt.Errorf("rad2deg requires 1 numeric arg")
		}
		return exprVal{kind: valNumber, num: vals[0].num * (180.0 / math.Pi)}, nil

	case "clamp":
		if len(vals) != 3 || vals[0].kind != valNumber || vals[1].kind != valNumber || vals[2].kind != valNumber {
			return exprVal{}, fmt.Errorf("clamp requires 3 numeric args")
		}
		v := math.Max(vals[1].num, math.Min(vals[2].num, vals[0].num))
		return exprVal{kind: valNumber, num: v}, nil

	case "abs":
		if len(vals) != 1 || vals[0].kind != valNumber {
			return exprVal{}, fmt.Errorf("abs requires 1 numeric arg")
		}
		return exprVal{kind: valNumber, num: math.Abs(vals[0].num)}, nil

	case "sqrt":
		if len(vals) != 1 || vals[0].kind != valNumber || vals[0].num < 0 {
			return exprVal{}, fmt.Errorf("sqrt requires 1 non-negative numeric arg")
		}
		return exprVal{kind: valNumber, num: math.Sqrt(vals[0].num)}, nil

	case "min":
		if len(vals) < 2 {
			return exprVal{}, fmt.Errorf("min requires at least 2 numeric args")
		}
		best := vals[0].num
		for _, v := range vals {
			if v.kind != valNumber {
				return exprVal{}, fmt.Errorf("min requires numeric args")
			}
			if v.num < best {
				best = v.num
			}
		}
		return exprVal{kind: valNumber, num: best}, nil

	case "max":
		if len(vals) < 2 {
			return exprVal{}, fmt.Errorf("max requires at least 2 numeric args")
		}
		best := vals[0].num
		for _, v := range vals {
			if v.kind != valNumber {
				return exprVal{}, fmt.Errorf("max requires numeric args")
			}
			if v.num > best {
				best = v.num
			}
		}
		return exprVal{kind: valNumber, num: best}, nil

	case "angle3p":
		if len(vals) != 3 || vals[0].kind != valVec2 || vals[1].kind != valVec2 || vals[2].kind != valVec2 {
			return exprVal{}, fmt.Errorf("angle3p requires 3 vec2 args")
		}
		ux, uy := vals[0].vec.x-vals[1].vec.x, vals[0].vec.y-vals[1].vec.y
		wx, wy := vals[2].vec.x-vals[1].vec.x, vals[2].vec.y-vals[1].vec.y
		nu := math.Hypot(ux, uy)
		nw := math.Hypot(wx, wy)
		if nu < 1e-6 || nw < 1e-6 {
			return exprVal{}, errMissingKeypoint
		}
		cosVal := math.Max(-1.0, math.Min(1.0, (ux*wx+uy*wy)/(nu*nw)))
		return exprVal{kind: valNumber, num: math.Acos(cosVal) * (180.0 / math.Pi)}, nil

	case "lerp_y":
		if len(vals) != 3 || vals[0].kind != valVec2 || vals[1].kind != valVec2 || vals[2].kind != valNumber {
			return exprVal{}, fmt.Errorf("lerp_y requires (vec2, vec2, number)")
		}
		a, c, bx := vals[0].vec, vals[1].vec, vals[2].num
		dx := c.x - a.x
		// Adaptive near-vertical threshold: 10px for pixel coords (>2.0), 1e-3 for normalized coords.
		eps := 1e-3
		if math.Abs(a.x) > 2.0 || math.Abs(c.x) > 2.0 || math.Abs(a.y) > 2.0 || math.Abs(c.y) > 2.0 {
			eps = 10.0
		}
		if math.Abs(dx) < eps {
			return exprVal{kind: valNumber, num: 0.5 * (a.y + c.y)}, nil
		}
		return exprVal{kind: valNumber, num: a.y + (c.y-a.y)/dx*(bx-a.x)}, nil

	default:
		return exprVal{}, fmt.Errorf("unsupported function %q", n.name)
	}
}
