package billingexpr

import (
	"fmt"
	"math"
	"strings"

	"github.com/expr-lang/expr/ast"
	"github.com/expr-lang/expr/parser"
	"github.com/shopspring/decimal"
)

// ConvertPrices rewrites monetary literals only. Keep the expression in the
// visual editor's grammar and preserve conditions, quantities and discounts.
func ConvertPrices(expression string, rate float64, toCNY bool) (string, error) {
	if rate <= 0 || math.IsNaN(rate) || math.IsInf(rate, 0) {
		return "", fmt.Errorf("invalid USD/CNY exchange rate")
	}
	if _, err := CompileFromCache(expression); err != nil {
		return "", err
	}
	_, body := ParseExprVersion(expression)
	tree, err := parser.Parse(body)
	if err != nil {
		return "", err
	}
	if err = validateFixedPricingTree(tree.Node); err != nil {
		return "", fmt.Errorf("currency conversion requires tier prices: %w", err)
	}
	var prices []ast.Node
	if !collectPriceLiterals(tree.Node, &prices) {
		return "", fmt.Errorf("currency conversion requires explicit unit prices in each tier")
	}
	source := []rune(body)
	var result strings.Builder
	result.WriteString(strings.TrimSuffix(expression, body))
	pos := 0
	fx := decimal.NewFromFloat(rate)
	for _, node := range prices {
		loc := node.Location()
		if loc.From < pos || loc.To > len(source) || loc.From >= loc.To {
			return "", fmt.Errorf("invalid price location")
		}
		amount, _ := requestRuleNumber(node)
		if math.IsInf(amount, 0) || math.IsNaN(amount) || amount < 0 {
			return "", fmt.Errorf("invalid unit price")
		}
		value := decimal.NewFromFloat(amount)
		if toCNY {
			value = value.Mul(fx)
		} else {
			value = value.DivRound(fx, 24)
		}
		converted, _ := value.Float64()
		if math.IsInf(converted, 0) || converted == 0 && amount != 0 {
			return "", fmt.Errorf("converted unit price out of range")
		}
		result.WriteString(string(source[pos:loc.From]))
		result.WriteString(value.String())
		pos = loc.To
	}
	result.WriteString(string(source[pos:]))
	converted := result.String()
	if _, err = CompileFromCache(converted); err != nil {
		return "", err
	}
	return converted, nil
}

func collectPriceLiterals(node ast.Node, prices *[]ast.Node) bool {
	if _, ok := requestRuleNumber(node); ok {
		*prices = append(*prices, node)
		return true
	}
	switch n := node.(type) {
	case *ast.ConditionalNode:
		return collectPriceLiterals(n.Exp1, prices) && collectPriceLiterals(n.Exp2, prices)
	case *ast.CallNode:
		if id, ok := n.Callee.(*ast.IdentifierNode); ok {
			switch id.Value {
			case "tier":
				return collectPriceLiterals(n.Arguments[1], prices)
			case "fixed":
				return collectPriceLiterals(n.Arguments[0], prices)
			}
		}
	case *ast.BinaryNode:
		switch n.Operator {
		case "+", "-":
			return collectPriceLiterals(n.Left, prices) && collectPriceLiterals(n.Right, prices)
		case "/":
			divisor, ok := requestRuleNumber(n.Right)
			return ok && divisor > 0 && collectPriceLiterals(n.Left, prices)
		case "*":
			if containsPricingMarker(n.Left) {
				return collectPriceLiterals(n.Left, prices)
			}
			if containsPricingMarker(n.Right) {
				return collectPriceLiterals(n.Right, prices)
			}
			if _, ok := requestRuleNumber(n.Right); ok {
				return collectPriceLiterals(n.Right, prices)
			}
			if _, ok := requestRuleNumber(n.Left); ok {
				return collectPriceLiterals(n.Left, prices)
			}
		}
	}
	return false
}
