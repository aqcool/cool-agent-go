// Package filter evaluates document conditions shared by retrieval and in-memory search.
package filter

import (
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"runtime/debug"
	"strings"
	"time"

	"github.com/aqcool/cool-agent-go/knowledge/document"
	"github.com/aqcool/cool-agent-go/knowledge/searchfilter"
	"github.com/aqcool/cool-agent-go/knowledge/source"
	"github.com/aqcool/cool-agent-go/log"
)

const (
	idField        = "id"
	nameField      = "name"
	contentField   = "content"
	createdAtField = "created_at"
	updatedAtField = "updated_at"
	metadataField  = "metadata"

	valueTypeString = "string"
	valueTypeNumber = "number"
	valueTypeBool   = "bool"
	valueTypeTime   = "time"
)

var comparisonFields = map[string]bool{
	idField:        true,
	nameField:      true,
	contentField:   true,
	metadataField:  true,
	createdAtField: true,
	updatedAtField: true,
}

// Predicate reports whether a document matches a compiled condition.
type Predicate func(doc *document.Document) bool

// Converter compiles a universal condition into a document predicate.
type Converter struct {
	// MultiValue matches individual elements of stored metadata arrays for IN.
	MultiValue bool
}

// Convert rejects invalid conditions and returns a reusable predicate.
func (c *Converter) Convert(cond *searchfilter.UniversalFilterCondition) (Predicate, error) {
	defer func() {
		if r := recover(); r != nil {
			stack := debug.Stack()
			log.Errorf(log.PanicPrefix+" panic in Converter Convert: %v\n%s", r, string(stack))
		}
	}()

	condFunc, err := c.convertCondition(cond)
	if err != nil || condFunc == nil {
		return condFunc, err
	}

	wrapperFunc := func(doc *document.Document) bool {
		defer func() {
			if r := recover(); r != nil {
				stack := debug.Stack()
				log.Errorf(log.PanicPrefix+" panic in condition function: %v\n%s", r, string(stack))
			}
		}()
		return condFunc(doc)
	}

	return wrapperFunc, nil
}

func (c *Converter) convertCondition(cond *searchfilter.UniversalFilterCondition) (Predicate, error) {
	if cond == nil {
		return nil, fmt.Errorf("nil condition")
	}

	switch cond.Operator {
	case searchfilter.OperatorAnd, searchfilter.OperatorOr:
		return c.buildLogicalCondition(cond)
	case searchfilter.OperatorEqual, searchfilter.OperatorNotEqual,
		searchfilter.OperatorGreaterThan, searchfilter.OperatorGreaterThanOrEqual,
		searchfilter.OperatorLessThan, searchfilter.OperatorLessThanOrEqual:
		return c.buildComparisonCondition(cond)
	case searchfilter.OperatorIn, searchfilter.OperatorNotIn:
		return c.buildInCondition(cond)
	case searchfilter.OperatorBetween:
		return c.buildBetweenCondition(cond)
	case searchfilter.OperatorLike, searchfilter.OperatorNotLike:
		return c.buildLikeCondition(cond)
	default:
		return nil, fmt.Errorf("unsupported operation: %s", cond.Operator)
	}
}

func (c *Converter) buildLogicalCondition(cond *searchfilter.UniversalFilterCondition) (Predicate, error) {
	conds, ok := cond.Value.([]*searchfilter.UniversalFilterCondition)
	if !ok {
		return nil, fmt.Errorf("invalid logical condition: value must be of type []*searchfilter.UniversalFilterCondition: %v", cond.Value)
	}
	var condFuncs []Predicate
	for _, child := range conds {
		childFunc, err := c.convertCondition(child)
		if err != nil {
			return nil, err
		}
		if childFunc != nil {
			condFuncs = append(condFuncs, childFunc)
		}
	}

	if len(condFuncs) == 0 {
		return nil, fmt.Errorf("no valid sub-conditions in logical condition")
	}

	condFunc := func(doc *document.Document) bool {
		isAndCondition := cond.Operator == searchfilter.OperatorAnd
		// evaluate each child condition
		// 逐个计算子条件。
		for _, childFunc := range condFuncs {
			preCondResult := childFunc(doc)
			// or condition short circuit
			// 逻辑或满足时短路返回。
			if !isAndCondition && preCondResult {
				return true
			}

			// and condition short circuit
			// 逻辑与不满足时短路返回。
			if isAndCondition && !preCondResult {
				return false
			}
		}

		return isAndCondition
	}

	return condFunc, nil
}

func containsValue(value, want any) bool {
	v := reflect.ValueOf(value)
	if v.Kind() != reflect.Slice {
		return Equal(value, want)
	}
	for i := 0; i < v.Len(); i++ {
		if Equal(v.Index(i).Interface(), want) {
			return true
		}
	}
	return false
}

func (c *Converter) buildInCondition(cond *searchfilter.UniversalFilterCondition) (Predicate, error) {
	if !isValidField(cond.Field) {
		return nil, fmt.Errorf(`field name only be in ["id", "name", "content", "created_at", "updated_at", "metadata.*"]: %s`, cond.Field)
	}
	s := reflect.ValueOf(cond.Value)
	if s.Kind() != reflect.Slice || s.Len() <= 0 {
		return nil, fmt.Errorf("in operator value must be a slice with at least one value: %v", cond.Value)
	}

	equal := reflect.DeepEqual
	if c.MultiValue {
		equal = containsValue
	}
	itemNum := s.Len()
	condFunc := func(doc *document.Document) bool {
		docValue, ok := fieldValue(doc, cond.Field)
		if !ok {
			log.Errorf("field %s not found in document", cond.Field)
			return false
		}

		var found bool
		for i := 0; i < itemNum; i++ {
			if equal(docValue, s.Index(i).Interface()) {
				found = true
				break
			}
		}

		// in condition is true if any value is found
		// 命中任一值即满足集合包含条件。
		if cond.Operator == searchfilter.OperatorIn {
			return found
		}

		// not in condition is true if no value is found
		// 未命中任何值才满足集合排除条件。
		return !found
	}
	return condFunc, nil
}

func (c *Converter) buildBetweenCondition(cond *searchfilter.UniversalFilterCondition) (Predicate, error) {
	value := reflect.ValueOf(cond.Value)
	if value.Kind() != reflect.Slice || value.Len() != 2 {
		return nil, fmt.Errorf("between operator value must be a slice with two elements: %v", cond.Value)
	}

	var condFuncs []Predicate
	for i := 0; i < 2; i++ {
		op := searchfilter.OperatorGreaterThanOrEqual
		if i == 1 {
			op = searchfilter.OperatorLessThanOrEqual
		}
		fn, err := c.buildComparisonCondition(&searchfilter.UniversalFilterCondition{
			Field:    cond.Field,
			Operator: op,
			Value:    value.Index(i).Interface(),
		})
		if err != nil {
			return nil, err
		}
		if fn != nil {
			condFuncs = append(condFuncs, fn)
		}
	}

	condFunc := func(doc *document.Document) bool {
		for _, fn := range condFuncs {
			if !fn(doc) {
				return false
			}
		}
		return true
	}
	return condFunc, nil
}

func (c *Converter) buildLikeCondition(cond *searchfilter.UniversalFilterCondition) (Predicate, error) {
	if !isValidField(cond.Field) {
		return nil, fmt.Errorf(`field name only be in ["id", "name", "content", "created_at", "updated_at", "metadata.*"]: %s`, cond.Field)
	}
	pattern, ok := cond.Value.(string)
	if !ok {
		return nil, fmt.Errorf("like operator requires a string pattern")
	}
	regexPattern := likePatternToRegex(pattern)

	re, err := regexp.Compile(regexPattern)
	if err != nil {
		return nil, fmt.Errorf("invalid regex pattern converted from LIKE: %s, error: %v", pattern, err)
	}

	condFunc := func(doc *document.Document) bool {
		docValue, ok := fieldValue(doc, cond.Field)
		if !ok {
			log.Errorf("field %s not found in document", cond.Field)
			return false
		}
		docStr, ok := docValue.(string)
		if !ok {
			log.Errorf("like operator requires string document field value: %v", docValue)
			return false
		}
		matched := re.MatchString(docStr)
		if cond.Operator == searchfilter.OperatorLike {
			return matched
		}
		return !matched
	}
	return condFunc, nil
}

func (c *Converter) buildComparisonCondition(cond *searchfilter.UniversalFilterCondition) (Predicate, error) {
	if !isValidField(cond.Field) {
		return nil, fmt.Errorf(`field name only be in ["id", "name", "content", "created_at", "updated_at", "metadata.*"]: %s`, cond.Field)
	}

	condFunc := func(doc *document.Document) bool {
		docValue, ok := fieldValue(doc, cond.Field)
		if !ok {
			log.Errorf("field %s not found in document", cond.Field)
			return false
		}

		switch valueType(cond.Value) {
		case valueTypeString:
			return compareString(docValue, cond.Value, cond.Operator)
		case valueTypeNumber:
			return compareNumber(docValue, cond.Value, cond.Operator)
		case valueTypeTime:
			return compareTime(docValue, cond.Value, cond.Operator)
		case valueTypeBool:
			return compareBool(docValue, cond.Value, cond.Operator)
		default:
			log.Errorf("this value is unsupported comparison operator: %v - %v", cond.Value, cond.Operator)
		}
		return false
	}
	return condFunc, nil
}

func valueType(value any) string {
	if _, ok := value.(json.Number); ok {
		return valueTypeNumber
	}
	switch reflect.ValueOf(value).Kind() {
	case reflect.String:
		return valueTypeString
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64,
		reflect.Float32, reflect.Float64:
		return valueTypeNumber
	case reflect.Bool:
		return valueTypeBool
	default:
		if _, ok := value.(time.Time); ok {
			return valueTypeTime
		}
	}
	return ""
}

func compareString(docValue any, condValue any, operator string) bool {
	docStr, ok1 := docValue.(string)
	condStr, ok2 := condValue.(string)
	if !ok1 || !ok2 {
		log.Errorf("string comparison requires string values: %v, %v", docValue, condValue)
		return false
	}

	switch operator {
	case searchfilter.OperatorEqual:
		return docStr == condStr
	case searchfilter.OperatorNotEqual:
		return docStr != condStr
	case searchfilter.OperatorGreaterThan:
		return docStr > condStr
	case searchfilter.OperatorGreaterThanOrEqual:
		return docStr >= condStr
	case searchfilter.OperatorLessThan:
		return docStr < condStr
	case searchfilter.OperatorLessThanOrEqual:
		return docStr <= condStr
	default:
		log.Errorf("this string comparison operator is unsupported: %s", operator)
	}
	return false
}

func compareBool(docValue any, condValue any, operator string) bool {
	docBool, ok1 := docValue.(bool)
	condBool, ok2 := condValue.(bool)
	if !ok1 || !ok2 {
		log.Errorf("bool comparison requires bool values: %v, %v", docValue, condValue)
		return false
	}

	switch operator {
	case searchfilter.OperatorEqual:
		return docBool == condBool
	case searchfilter.OperatorNotEqual:
		return docBool != condBool
	default:
		log.Errorf("this bool comparison operator is unsupported: %s", operator)
	}
	return false
}

func compareTime(docValue any, condValue any, operator string) bool {
	docTime, ok1 := docValue.(time.Time)
	condTime, ok2 := condValue.(time.Time)
	if !ok1 || !ok2 {
		log.Errorf("time comparison requires time.Time values: %v, %v", docValue, condValue)
		return false
	}

	switch operator {
	case searchfilter.OperatorGreaterThan:
		return docTime.After(condTime)
	case searchfilter.OperatorGreaterThanOrEqual:
		return docTime.After(condTime) || docTime.Equal(condTime)
	case searchfilter.OperatorLessThan:
		return docTime.Before(condTime)
	case searchfilter.OperatorLessThanOrEqual:
		return docTime.Before(condTime) || docTime.Equal(condTime)
	default:
		log.Errorf("this time comparison operator is unsupported: %s", operator)
	}
	return false
}

// Equal compares metadata values across typed inputs and JSON store reads.
func Equal(a, b any) bool {
	if valueType(a) == valueTypeNumber && valueType(b) == valueTypeNumber {
		return compareNumber(a, b, searchfilter.OperatorEqual)
	}
	return reflect.DeepEqual(a, b)
}

func compareNumber(docValue any, condValue any, operator string) bool {
	// Avoid rounding adjacent large integer identifiers to the same float.
	a, okA := integer(docValue)
	b, okB := integer(condValue)
	if okA && okB {
		return compareOrdered(a, b, operator)
	}

	docNum, ok1 := toFloat64(docValue)
	condNum, ok2 := toFloat64(condValue)
	if !ok1 || !ok2 {
		log.Errorf("number comparison requires numeric values: %v, %v", docValue, condValue)
		return false
	}

	return compareOrdered(docNum, condNum, operator)
}

func integer(value any) (int64, bool) {
	if n, ok := value.(json.Number); ok {
		i, err := n.Int64()
		return i, err == nil
	}
	v := reflect.ValueOf(value)
	if v.CanInt() {
		return v.Int(), true
	}
	return 0, false
}

func compareOrdered[T int64 | float64](docNum, condNum T, operator string) bool {
	switch operator {
	case searchfilter.OperatorEqual:
		return docNum == condNum
	case searchfilter.OperatorNotEqual:
		return docNum != condNum
	case searchfilter.OperatorGreaterThan:
		return docNum > condNum
	case searchfilter.OperatorGreaterThanOrEqual:
		return docNum >= condNum
	case searchfilter.OperatorLessThan:
		return docNum < condNum
	case searchfilter.OperatorLessThanOrEqual:
		return docNum <= condNum
	default:
		log.Errorf("this number comparison operator is unsupported: %s", operator)
	}
	return false
}

func toFloat64(value any) (float64, bool) {
	if n, ok := value.(json.Number); ok {
		f, err := n.Float64()
		return f, err == nil
	}
	v := reflect.ValueOf(value)
	switch v.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return float64(v.Int()), true
	case reflect.Float32, reflect.Float64:
		return v.Float(), true
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return float64(v.Uint()), true
	default:
		log.Errorf("unsupported value type: %v", value)
	}
	return 0, false
}

func isValidField(field string) bool {
	if _, ok := comparisonFields[field]; ok {
		return true
	}

	// metadata fields are prefixed with source.MetadataFieldPrefix
	// 元数据字段带有来源包定义的元数据前缀。
	if strings.HasPrefix(field, source.MetadataFieldPrefix) {
		return true
	}
	return false
}

func fieldValue(doc *document.Document, field string) (any, bool) {
	if doc == nil || field == "" {
		return nil, false
	}

	switch field {
	case idField:
		return doc.ID, true
	case nameField:
		return doc.Name, true
	case contentField:
		return doc.Content, true
	case createdAtField:
		return doc.CreatedAt, true
	case updatedAtField:
		return doc.UpdatedAt, true
	default:
		if !strings.HasPrefix(field, source.MetadataFieldPrefix) {
			return nil, false
		}

		// metadata fields
		// 元数据字段。
		elementKey := strings.TrimPrefix(field, source.MetadataFieldPrefix)
		if val, ok := doc.Metadata[elementKey]; ok {
			return val, true
		}
	}
	return nil, false
}

func likePatternToRegex(regexPattern string) string {
	options := map[string]bool{
		"caseInsensitive": false,
		"exactMatch":      true,
	}

	regexPattern = regexp.QuoteMeta(regexPattern)
	regexPattern = strings.ReplaceAll(regexPattern, `%`, ".*")
	regexPattern = strings.ReplaceAll(regexPattern, `_`, ".")

	modifiers := ""
	if options["caseInsensitive"] {
		modifiers = "(?i)"
	}

	if options["exactMatch"] {
		return modifiers + "^" + regexPattern + "$"
	}
	return modifiers + regexPattern
}

// NormalizeFields expands bare metadata keys from agent filters without
// changing the request or the system fields used by vector backends.
func NormalizeFields(cond *searchfilter.UniversalFilterCondition) (*searchfilter.UniversalFilterCondition, error) {
	if cond == nil {
		return nil, nil
	}
	return normalizeFields(cond, 0)
}

func normalizeFields(cond *searchfilter.UniversalFilterCondition, depth int) (*searchfilter.UniversalFilterCondition, error) {
	if cond == nil || depth > 32 {
		return nil, fmt.Errorf("invalid filter depth or missing condition")
	}
	out := *cond
	if cond.Operator != searchfilter.OperatorAnd && cond.Operator != searchfilter.OperatorOr {
		if cond.Field != "" && !isValidField(cond.Field) {
			out.Field = source.MetadataFieldPrefix + cond.Field
		}
		return &out, nil
	}
	children, ok := cond.Value.([]*searchfilter.UniversalFilterCondition)
	if !ok || len(children) == 0 {
		return nil, fmt.Errorf("empty or invalid logical filter")
	}
	normalized := make([]*searchfilter.UniversalFilterCondition, len(children))
	for i, child := range children {
		next, err := normalizeFields(child, depth+1)
		if err != nil {
			return nil, err
		}
		normalized[i] = next
	}
	out.Value = normalized
	return &out, nil
}
