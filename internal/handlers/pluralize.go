package handlers

// pluralize devolve apenas o sufixo para plural: "" se count == 1, senão "s".
// Ex: fmt.Sprintf("%d minute%s", n, pluralize(n))
func pluralize(count int) string {
	if count == 1 {
		return ""
	}
	return "s"
}
