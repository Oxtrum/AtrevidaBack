package handlers

import (
	"encoding/base64"
	"errors"
	"net/http"
	"strings"

	"atrevida-agenda-api/models"
	"atrevida-agenda-api/pagination"
	"atrevida-agenda-api/services"
	"atrevida-agenda-api/utils"

	"github.com/gin-gonic/gin"
)

type archivosReporteResponse struct {
	// Nombre base de los archivos, sin extension.
	Nombre string `json:"nombre" example:"reporte-diario-2026-11-29"`
	// PDF del reporte en base64 (se decodifica y se guarda como <nombre>.pdf).
	PDFBase64 string `json:"pdf_base64" example:"JVBERi0xLjMK..."`
	// El reporte completo; es el mismo JSON que se adjunta al correo.
	Reporte *models.ReportePeriodico `json:"reporte"`
}

type enviarReporteRequest struct {
	// Tipo del reporte: diario, semanal o mensual.
	Tipo string `json:"tipo" example:"semanal"`
	// Cualquier dia del periodo (YYYY-MM-DD). Vacio = hoy. No puede ser futura.
	Fecha string `json:"fecha,omitempty" example:"2026-11-29"`
}

type ejecutarReportesRequest struct {
	// Dia que se reporta (YYYY-MM-DD). Vacio = hoy en la zona del negocio.
	Fecha string `json:"fecha,omitempty" example:"2026-11-29"`
	// Tipos a enviar; vacio = los que tocan ese dia (diario siempre, semanal el domingo, mensual el ultimo dia del mes).
	Tipos []string `json:"tipos,omitempty" example:"diario"`
	// true reenvia aunque ya se haya enviado.
	Forzar bool `json:"forzar,omitempty" example:"false"`
}

type ejecutarReportesResponse struct {
	// Lo que paso con cada reporte.
	Resultados []services.ResultadoEnvio `json:"resultados"`
}

type enviosReportesFiltrosCursor struct {
	Tipo string `json:"tipo,omitempty"`
}

type enviosReportesResponse struct {
	// Envios de la pagina, del mas reciente al mas antiguo.
	Envios []models.EnvioReporte `json:"envios"`
	// Paginacion (cursor de la siguiente pagina y total si se pidio).
	Paginacion *pagination.Metadata `json:"paginacion,omitempty"`
}

func statusReportesError(err error) int {
	if errors.Is(err, services.ErrReportesDeshabilitados) {
		return http.StatusConflict
	}
	msg := strings.ToLower(err.Error())
	for _, palabra := range []string{"invalido", "formato", "no puede ser futura", "requerido"} {
		if strings.Contains(msg, palabra) {
			return http.StatusBadRequest
		}
	}
	return http.StatusInternalServerError
}

// GetArchivosReportePeriodico godoc
// @Summary Descargar un reporte periodico
// @Description Genera el reporte diario, semanal o mensual que contiene a la fecha y devuelve su PDF (en base64, para que viaje bien por API Gateway) y su JSON. Es exactamente lo que se adjunta al correo. Diario: el dia, comparado con el dia anterior y con el mismo dia de la semana pasada. Semanal: lunes a domingo, comparado con la semana anterior, mas las semanas del mes. Mensual: el mes, comparado con el mes anterior y con el mismo mes del anio pasado, mas los ultimos 6 meses. Ninguna lista se recorta. Requiere token Bearer con rol admin_sys.
// @Tags Reportes periodicos
// @Produce json
// @Param Authorization header string true "Token Bearer" default(Bearer <token>)
// @Param tipo query string true "diario, semanal o mensual" Enums(diario,semanal,mensual)
// @Param fecha query string false "Cualquier dia del periodo, YYYY-MM-DD (por defecto hoy)"
// @Success 200 {object} utils.APIResponse{data=archivosReporteResponse}
// @Failure 400 {object} utils.APIResponse "Error de validacion: tipo invalido, fecha con formato invalido o futura"
// @Failure 401 {object} utils.APIResponse "Token requerido, invalido o expirado"
// @Failure 403 {object} utils.APIResponse "Usuario no autorizado"
// @Failure 500 {object} utils.APIResponse "Error interno del servidor"
// @Security BearerAuth
// @Router /bd/reportes/periodicos/archivos [get]
func (h *Container) GetArchivosReportePeriodico(c *gin.Context) {
	arch, err := h.ReportesEnvio.Archivos(c.Request.Context(), c.Query("tipo"), c.Query("fecha"))
	if err != nil {
		utils.RespondError(c, statusReportesError(err), err.Error())
		return
	}
	utils.Respond(c, http.StatusOK, archivosReporteResponse{
		Nombre: arch.Nombre, PDFBase64: base64.StdEncoding.EncodeToString(arch.PDF), Reporte: arch.Reporte,
	})
}

// PostEnviarReportePeriodico godoc
// @Summary Enviar un reporte periodico por correo
// @Description Genera y envia ahora, a los destinatarios configurados (REPORTES_DESTINO), el reporte del tipo y fecha pedidos, con el PDF y el JSON adjuntos. Sirve para reenviar uno que fallo o para pedir uno de otra fecha; no depende de que el envio automatico este habilitado. Queda en el historial como MANUAL. Si el correo falla responde 200 con estado ERROR y el detalle. Requiere token Bearer con rol admin_sys.
// @Tags Reportes periodicos
// @Accept json
// @Produce json
// @Param Authorization header string true "Token Bearer" default(Bearer <token>)
// @Param payload body enviarReporteRequest true "Tipo y fecha del reporte"
// @Success 200 {object} utils.APIResponse{data=services.ResultadoEnvio}
// @Failure 400 {object} utils.APIResponse "Error de validacion: tipo invalido, fecha con formato invalido o futura"
// @Failure 401 {object} utils.APIResponse "Token requerido, invalido o expirado"
// @Failure 403 {object} utils.APIResponse "Usuario no autorizado"
// @Failure 500 {object} utils.APIResponse "Error interno del servidor"
// @Security BearerAuth
// @Router /bd/reportes/periodicos/enviar [post]
func (h *Container) PostEnviarReportePeriodico(c *gin.Context) {
	var req enviarReporteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		utils.RespondError(c, http.StatusBadRequest, "body invalido")
		return
	}
	quien, _ := authenticatedUsername(c)
	res, err := h.ReportesEnvio.EnviarManual(c.Request.Context(), req.Tipo, req.Fecha, quien)
	if err != nil {
		utils.RespondError(c, statusReportesError(err), err.Error())
		return
	}
	mensaje := "Reporte enviado"
	if res.Estado != "ENVIADO" {
		mensaje = "No se pudo enviar el reporte"
	}
	utils.Respond(c, http.StatusOK, res, mensaje)
}

// PostEjecutarReportesProgramados godoc
// @Summary Ejecutar el envio nocturno de reportes
// @Description Hace lo mismo que el job de las 22:00: envia el reporte diario y, si corresponde, el semanal (domingo) y el mensual (ultimo dia del mes). Cada reporte automatico se envia una sola vez: si ya se envio se omite, salvo forzar=true; si fallo, se reintenta. Normalmente lo invoca EventBridge Scheduler directo al Lambda; este endpoint es la alternativa por HTTP. Requiere REPORTES_HABILITADO=true. Acepta token Bearer con rol admin_sys o el header X-Job-Secret.
// @Tags Reportes periodicos
// @Accept json
// @Produce json
// @Param Authorization header string false "Token Bearer (admin_sys) si no se usa X-Job-Secret" default(Bearer <token>)
// @Param X-Job-Secret header string false "Secreto interno del job"
// @Param payload body ejecutarReportesRequest false "Opciones (todas opcionales)"
// @Success 200 {object} utils.APIResponse{data=ejecutarReportesResponse}
// @Failure 400 {object} utils.APIResponse "Error de validacion: fecha o tipo invalidos"
// @Failure 401 {object} utils.APIResponse "Token o secreto requerido, invalido o expirado"
// @Failure 403 {object} utils.APIResponse "Usuario no autorizado"
// @Failure 409 {object} utils.APIResponse "Envio automatico deshabilitado (REPORTES_HABILITADO)"
// @Failure 500 {object} utils.APIResponse "Error interno del servidor"
// @Security BearerAuth
// @Router /bd/reportes/periodicos/ejecutar [post]
func (h *Container) PostEjecutarReportesProgramados(c *gin.Context) {
	var req ejecutarReportesRequest
	if c.Request.ContentLength != 0 {
		if err := c.ShouldBindJSON(&req); err != nil {
			utils.RespondError(c, http.StatusBadRequest, "body invalido")
			return
		}
	}
	resultados, err := h.ReportesEnvio.EjecutarProgramado(c.Request.Context(), h.ReportesEnvio.Ahora(), services.OpcionesEjecucion{
		Fecha: req.Fecha, Tipos: req.Tipos, Forzar: req.Forzar,
	})
	if err != nil {
		utils.RespondError(c, statusReportesError(err), err.Error())
		return
	}
	utils.Respond(c, http.StatusOK, ejecutarReportesResponse{Resultados: resultados})
}

// GetEnviosReportes godoc
// @Summary Historial de envios de reportes
// @Description Lista los envios de reportes periodicos (automaticos y manuales), del mas reciente al mas antiguo, con su estado y el error si fallo. Paginado. Requiere token Bearer con rol admin_sys.
// @Tags Reportes periodicos
// @Produce json
// @Param Authorization header string true "Token Bearer" default(Bearer <token>)
// @Param tipo query string false "diario, semanal o mensual" Enums(diario,semanal,mensual)
// @Param limit query int false "Tamano de pagina" example(20)
// @Param cursor query string false "Cursor de la pagina siguiente"
// @Param include_total query bool false "Incluir el total de envios"
// @Success 200 {object} utils.APIResponse{data=enviosReportesResponse}
// @Failure 400 {object} utils.APIResponse "Error de validacion: tipo, limit o cursor invalidos"
// @Failure 401 {object} utils.APIResponse "Token requerido, invalido o expirado"
// @Failure 403 {object} utils.APIResponse "Usuario no autorizado"
// @Failure 500 {object} utils.APIResponse "Error interno del servidor"
// @Security BearerAuth
// @Router /bd/reportes/periodicos/envios [get]
func (h *Container) GetEnviosReportes(c *gin.Context) {
	page, ok := parsePagination(c)
	if !ok {
		return
	}
	includeTotal, ok := parseIncludeTotal(c)
	if !ok {
		return
	}
	filtros := enviosReportesFiltrosCursor{Tipo: strings.TrimSpace(c.Query("tipo"))}
	after, ok := decodeOffsetCursor(c, page, "envios-reportes", filtros)
	if !ok {
		return
	}
	filtro := services.FiltroEnviosInput{Tipo: filtros.Tipo, PageLimit: page.QueryLimit(), Offset: after.Offset}
	envios, err := h.ReportesEnvio.ListarEnvios(filtro)
	if err != nil {
		utils.RespondError(c, statusReportesError(err), err.Error())
		return
	}
	envios, metadata, err := pagination.Build(envios, page, "envios-reportes", filtros, func(models.EnvioReporte) any {
		return pagination.OffsetPosition{Offset: after.Offset + page.Limit}
	})
	if err != nil {
		utils.RespondError(c, http.StatusInternalServerError, err.Error())
		return
	}
	if includeTotal {
		filtro.PageLimit, filtro.Offset = 0, 0
		total, err := h.ReportesEnvio.ContarEnvios(filtro)
		if err != nil {
			utils.RespondError(c, statusReportesError(err), err.Error())
			return
		}
		pagination.AddTotal(metadata, total)
	}
	utils.Respond(c, http.StatusOK, enviosReportesResponse{Envios: envios, Paginacion: metadata})
}

// GetEstadoReportes godoc
// @Summary Configuracion de los reportes por correo
// @Description Dice si el envio automatico de las 22:00 esta activo, si hay cuenta de correo configurada y a quien se envia. No expone secretos. Requiere token Bearer con rol admin_sys.
// @Tags Reportes periodicos
// @Produce json
// @Param Authorization header string true "Token Bearer" default(Bearer <token>)
// @Success 200 {object} utils.APIResponse{data=services.EstadoReportes}
// @Failure 401 {object} utils.APIResponse "Token requerido, invalido o expirado"
// @Failure 403 {object} utils.APIResponse "Usuario no autorizado"
// @Security BearerAuth
// @Router /bd/reportes/periodicos/estado [get]
func (h *Container) GetEstadoReportes(c *gin.Context) {
	utils.Respond(c, http.StatusOK, h.ReportesEnvio.Estado())
}
