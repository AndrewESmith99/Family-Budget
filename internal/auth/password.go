package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"
)

var ErrPassword = errors.New("use a new password of 15 to 256 characters")

// Accept only our known profile. Never take memory or CPU limits from the database.
const hashPrefix = "$argon2id$v=19$m=19456,t=2,p=1$"

func derive(password string, salt []byte) []byte {
	return argon2.IDKey([]byte(password), salt, 2, 19*1024, 1, 32)
}

func hashPassword(password string) (string, error) {
	n := utf8.RuneCountInString(password)
	if n < 15 || n > 256 || !utf8.ValidString(password) || strings.TrimSpace(password) == "" {
		return "", ErrPassword
	}
	salt := make([]byte, 16)
	rand.Read(salt)
	encode := base64.RawStdEncoding.EncodeToString
	return hashPrefix + encode(salt) + "$" + encode(derive(password, salt)), nil
}

func matches(encoded, password string) bool {
	rest, ok := strings.CutPrefix(encoded, hashPrefix)
	if !ok {
		return false
	}
	saltText, hashText, ok := strings.Cut(rest, "$")
	decode := base64.RawStdEncoding.Strict().DecodeString
	salt, saltErr := decode(saltText)
	hash, hashErr := decode(hashText)
	if !ok || saltErr != nil || hashErr != nil || len(salt) != 16 || len(hash) != 32 {
		return false
	}
	return subtle.ConstantTimeCompare(hash, derive(password, salt)) == 1
}
