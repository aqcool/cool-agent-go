package searchfilter

// Equal creates a condition for equality comparison.
// 创建等于条件。
func Equal(field string, value any) *UniversalFilterCondition {
	return &UniversalFilterCondition{
		Field:    field,
		Operator: OperatorEqual,
		Value:    value,
	}
}

// NotEqual creates a condition for inequality comparison.
// 创建不等于条件。
func NotEqual(field string, value any) *UniversalFilterCondition {
	return &UniversalFilterCondition{
		Field:    field,
		Operator: OperatorNotEqual,
		Value:    value,
	}
}

// GreaterThan creates a condition for greater than comparison.
// 创建大于条件。
func GreaterThan(field string, value any) *UniversalFilterCondition {
	return &UniversalFilterCondition{
		Field:    field,
		Operator: OperatorGreaterThan,
		Value:    value,
	}
}

// GreaterThanOrEqual creates a condition for greater than or equal comparison.
// 创建大于等于条件。
func GreaterThanOrEqual(field string, value any) *UniversalFilterCondition {
	return &UniversalFilterCondition{
		Field:    field,
		Operator: OperatorGreaterThanOrEqual,
		Value:    value,
	}
}

// LessThan creates a condition for less than comparison.
// 创建小于条件。
func LessThan(field string, value any) *UniversalFilterCondition {
	return &UniversalFilterCondition{
		Field:    field,
		Operator: OperatorLessThan,
		Value:    value,
	}
}

// LessThanOrEqual creates a condition for less than or equal comparison.
// 创建小于等于条件。
func LessThanOrEqual(field string, value any) *UniversalFilterCondition {
	return &UniversalFilterCondition{
		Field:    field,
		Operator: OperatorLessThanOrEqual,
		Value:    value,
	}
}

// In creates a condition for IN operator.
// 创建属于指定集合的条件。
func In(field string, values ...any) *UniversalFilterCondition {
	return &UniversalFilterCondition{
		Field:    field,
		Operator: OperatorIn,
		Value:    values,
	}
}

// NotIn creates a condition for NOT IN operator.
// 创建不属于指定集合的条件。
func NotIn(field string, values ...any) *UniversalFilterCondition {
	return &UniversalFilterCondition{
		Field:    field,
		Operator: OperatorNotIn,
		Value:    values,
	}
}

// Like creates a condition for LIKE operator (pattern matching).
// 创建模式匹配条件。
func Like(field string, pattern string) *UniversalFilterCondition {
	return &UniversalFilterCondition{
		Field:    field,
		Operator: OperatorLike,
		Value:    pattern,
	}
}

// NotLike creates a condition for NOT LIKE operator.
// 创建模式不匹配条件。
func NotLike(field string, pattern string) *UniversalFilterCondition {
	return &UniversalFilterCondition{
		Field:    field,
		Operator: OperatorNotLike,
		Value:    pattern,
	}
}

// Between creates a condition for BETWEEN operator.
// 创建区间条件。
func Between(field string, min, max any) *UniversalFilterCondition {
	return &UniversalFilterCondition{
		Field:    field,
		Operator: OperatorBetween,
		Value:    []any{min, max},
	}
}

// And creates a condition that combines multiple conditions with AND logic.
// 用逻辑与组合多个条件。
func And(conditions ...*UniversalFilterCondition) *UniversalFilterCondition {
	return &UniversalFilterCondition{
		Operator: OperatorAnd,
		Value:    conditions,
	}
}

// Or creates a condition that combines multiple conditions with OR logic.
// 用逻辑或组合多个条件。
func Or(conditions ...*UniversalFilterCondition) *UniversalFilterCondition {
	return &UniversalFilterCondition{
		Operator: OperatorOr,
		Value:    conditions,
	}
}
