package middleware

import (
	"os"

	"filevault/pkg/auth"
)

// parseFromEnv validates a JWT using the shared JWT_SECRET.
func parseFromEnv(token string) (userID, username string, err error) {
	return auth.ParseToken(os.Getenv("JWT_SECRET"), token)
}
