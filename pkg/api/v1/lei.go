package api

type LEIValidation struct {
	LEI   string `json:"lei"`
	Valid bool   `json:"valid"`
	Error string `json:"error,omitempty"`
}
