package memory

import "encoding/base64"

// cursor is the decoded form of an opaque pagination cursor.
type cursor struct {
	Filter string `json:"filter"`
	Sort   string `json:"sort"`
	ID     string `json:"id"`
}

func makeCursor(filter, sort, id string) string {
	return base64.RawURLEncoding.EncodeToString([]byte(JSON(cursor{filter, sort, id})))
}
