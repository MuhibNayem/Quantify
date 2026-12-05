package groups

import (
	"inventory/backend/internal/app"
	"inventory/backend/internal/handlers"
	"inventory/backend/internal/middleware"
	"inventory/backend/internal/repository"

	"github.com/gin-gonic/gin"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	swaggerFiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"
)

func RegisterPublic(r *gin.Engine, c *app.Container, roleRepo repository.RoleRepository) {
	readyHandler := handlers.NewReadyHandler(c.DB, c.Redis, c.AMQP, c.Uploader).WithRoleSync(c.RoleSync)
	paymentHandler := c.PaymentHandler

	publicRoutes := r.Group("/")
	{
		publicRoutes.GET("/health", handlers.HealthCheck)
		publicRoutes.GET("/ready", readyHandler.Ready)
		publicRoutes.GET("/ws", func(ctx *gin.Context) {
			handlers.ServeWs(c.Hub, ctx, c.Notifications, roleRepo, c.Cfg)
		})
		publicRoutes.GET("/metrics", gin.WrapH(promhttp.Handler()))
		publicRoutes.GET("/swagger/*any", ginSwagger.WrapHandler(swaggerFiles.Handler))
	}

	webhookRoutes := r.Group("/webhooks")
	{
		webhookRoutes.POST("/:name", c.Integrations.HandleWebhook)
	}

	paymentRoutes := r.Group("/payment")
	{
		paymentRoutes.POST("/create", paymentHandler.CreatePayment)
		paymentRoutes.POST("/success", paymentHandler.PaymentSuccess)
		paymentRoutes.POST("/fail", paymentHandler.PaymentFail)
		paymentRoutes.POST("/cancel", paymentHandler.PaymentCancel)
		paymentRoutes.POST("/ipn", paymentHandler.HandleSSLCommerzIPN)
	}

	authLimit := middleware.RateLimit(c.Cfg.AuthRateLimitRequests, c.Cfg.AuthRateLimitWindow, "auth")

	publicAPI := r.Group("/api/v1")
	{
		publicAPI.GET("/features", c.Feature.GetFeatures)
		if c.PublicPOHandler != nil {
			publicPO := publicAPI.Group("/public/po")
			{
				publicPO.GET("/:token", c.PublicPOHandler.GetPublicPurchaseOrder)
				publicPO.POST("/:token/acknowledge", c.PublicPOHandler.AcknowledgePublicPurchaseOrder)
			}
		}
		authRoutes := publicAPI.Group("/auth")
		{
			authRoutes.POST("/login", authLimit, c.Auth.Login)
			authRoutes.POST("/login/mfa", authLimit, c.Auth.LoginMFA)
			authRoutes.POST("/oidc/exchange", authLimit, c.Auth.ExchangeOIDC)
			authRoutes.POST("/register", authLimit, c.Auth.Register)
			authRoutes.POST("/forgot-password", authLimit, c.Auth.ForgotPassword)
			authRoutes.POST("/reset-password", authLimit, c.Auth.ResetPassword)
			authRoutes.POST("/refresh", authLimit, c.Auth.Refresh)
			authRoutes.POST("/logout", c.Auth.Logout)
		}
	}
}
