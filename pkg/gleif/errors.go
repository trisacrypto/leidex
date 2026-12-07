package gleif

import (
	"fmt"
	"net/http"
)

type StatusError int

func (e StatusError) Error() string {
	return fmt.Sprintf("[%d] %s", e, http.StatusText(int(e)))
}
