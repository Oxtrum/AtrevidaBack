package handlers

import (
	"log"
	"net/http"

	"github.com/gin-gonic/gin"
)

// RevisarBajoStock corre despues de cada escritura exitosa (POST, PUT, PATCH, DELETE) y avisa por correo si algun item
// quedo en o bajo su stock minimo. El stock cambia por muchos caminos (atenciones, cobros de insumos, compras,
// ajustes, planes), asi que se revisa una sola vez aqui en vez de en cada uno. Cuando no hay nada nuevo cuesta dos
// consultas; el correo solo sale la primera vez que un item baja (ver services.AlertasStockService). Nunca cambia la
// respuesta que ya se armo: un fallo solo se registra en el log.
func (h *Container) RevisarBajoStock(c *gin.Context) {
	c.Next()
	if h.AlertasStock == nil {
		return
	}
	switch c.Request.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return
	}
	if c.Writer.Status() >= http.StatusBadRequest {
		return
	}
	if _, err := h.AlertasStock.Revisar(); err != nil {
		log.Printf("[alertas-stock] %v", err)
	}
}
