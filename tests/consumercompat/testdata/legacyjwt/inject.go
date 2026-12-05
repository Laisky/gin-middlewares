package legacyjwt

import (
	gmw8 "github.com/Laisky/gin-middlewares/v8"
	jwt6 "github.com/Laisky/go-utils/v6/jwt"
)

func inject(legacy jwt6.JWT) {
	_ = gmw8.WithAuthJWT(legacy)
}
