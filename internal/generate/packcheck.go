package generate

// PackCheck 是一次依赖预检的结果。
type PackCheck struct {
	OK            bool     `json:"ok"`
	Message       string   `json:"message"`
	MissingNodes  []string `json:"missingNodes,omitempty"`
	MissingModels []string `json:"missingModels,omitempty"`
	Detail        string   `json:"detail,omitempty"`
}
