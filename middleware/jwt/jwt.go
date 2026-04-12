package jwt

import (
	"AgentGo/common/code"
	"AgentGo/handler"
	"AgentGo/util"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

func Middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		//从header取token
		authorization := c.GetHeader("Authorization")
		if authorization == "" {
			c.AbortWithStatusJSON(http.StatusUnauthorized, handler.Fail(code.CodeUnauthorized))
			return
		}

		//解析Bearer Token
		parts := strings.SplitN(authorization, " ", 2)
		if len(parts) != 2 || parts[0] != "Bearer" {
			c.AbortWithStatusJSON(http.StatusUnauthorized, handler.Fail(code.CodeUnauthorized))
			return
		}
		tokenStr := parts[1]

		//验证token
		claims, err := util.ParseToken(tokenStr)
		if err != nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, handler.Fail(code.CodeUnauthorized))
			return
		}

		//set UserID
		c.Set("user_id", claims.UserID)
		c.Next()
	}
}
