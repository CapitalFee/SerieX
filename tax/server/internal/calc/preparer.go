package calc

// typedState makes the effective line amount available immediately to the
// downstream stages. Some older calculation stages intentionally ignore put's
// return value, so replacing the drawn value alone would leave the tax wrong.
// Only audited, always-calculated lines are accepted by the model and validate.
func (r *ret) typedState(key string, value int64) {
	switch key {
	case "16":
		r.l16 = value
	case "18":
		r.l18 = value
	case "21":
		r.l21 = value
	case "22":
		r.l22 = value
	case "25d":
		r.l25c += value - (r.l25a + r.l25b + r.l25c)
	}
}
