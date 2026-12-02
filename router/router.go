package router

import (
	"net/http"
	"time"

	"atrevida-agenda-api/handlers"

	"github.com/gin-contrib/cors"
	"github.com/gin-gonic/gin"
	swaggerFiles "github.com/swaggo/files"
	ginSwagger "github.com/swaggo/gin-swagger"
)

func Setup(h *handlers.Container) *gin.Engine {
	r := gin.Default()
	if err := r.SetTrustedProxies(nil); err != nil {
		panic(err)
	}
	r.Use(cors.New(cors.Config{
		AllowAllOrigins: true,
		AllowMethods: []string{
			http.MethodGet,
			http.MethodPost,
			http.MethodPut,
			http.MethodPatch,
			http.MethodDelete,
			http.MethodOptions,
		},
		AllowHeaders: []string{
			"Origin",
			"Content-Type",
			"Accept",
			"Authorization",
			"X-Requested-With",
		},
		ExposeHeaders: []string{
			"Content-Length",
		},
		MaxAge: 12 * time.Hour,
	}))

	r.GET("/", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"message": "Atrevida Fit - Agenda API"})
	})
	r.GET("/swagger/*any", ginSwagger.WrapHandler(swaggerFiles.Handler))
	r.GET("/docs", func(c *gin.Context) {
		c.Data(http.StatusOK, "text/html; charset=utf-8", []byte(`<!doctype html>
<html>
<head>
  <title>Atrevida Fit - API Docs</title>
  <meta charset="utf-8"/>
  <meta name="viewport" content="width=device-width, initial-scale=1">
</head>
<body>
  <script id="api-reference" data-url="/swagger/doc.json" data-configuration='{"theme":"purple","defaultHttpClient":{"targetKey":"shell","clientKey":"curl"},"defaultFonts":false}'></script>
  <script src="https://cdn.jsdelivr.net/npm/@scalar/api-reference"></script>
</body>
</html>`))
	})

	// Auth
	auth := r.Group("/auth")
	{
		auth.GET("/usuarios", h.AuthRequired, h.AdminSysRequired, h.GetUsuarios)
		auth.POST("/register", h.AuthRequired, h.AdminSysRequired, h.RegisterUsuario)
		auth.POST("/login", h.Login)
		auth.PATCH("/change-password", h.AuthRequired, h.CambiarPassword)
		auth.PATCH("/deactivate", h.AuthRequired, h.AdminSysRequired, h.ActualizarUsuarioActivo)
		auth.PATCH("/usuarios/password", h.AuthRequired, h.AdminSysRequired, h.RestablecerPasswordUsuario)
		auth.PATCH("/usuarios/local", h.AuthRequired, h.AdminSysRequired, h.ActualizarUsuarioLocal)
	}

	// Debug - Sheets
	debug := r.Group("/reservas")
	{
		debug.GET("/unfiltered", func(c *gin.Context) {
			handlers.RespondGoogleSheetsUnsupported(c)
		})
		debug.GET("/raw", func(c *gin.Context) {
			handlers.RespondGoogleSheetsUnsupported(c)
		})
		debug.GET("/celda-raw", func(c *gin.Context) {
			handlers.RespondGoogleSheetsUnsupported(c)
		})
	}

	// Sheets
	r.GET("/reservas", h.GetReservas)
	r.POST("/reservas", h.PostReserva)
	r.PATCH("/reservas", h.PatchReserva)
	r.GET("/servicios", h.GetServicios)
	r.GET("/combos", h.GetCombos)

	// BD
	bd := r.Group("/bd")
	// Tras cada escritura exitosa, avisa por correo si algun item quedo con bajo stock (solo la primera vez).
	bd.Use(h.RevisarBajoStock)
	{
		bd.GET("/categorias", h.GetCategorias)
		bd.POST("/categorias", h.AuthRequired, h.CoordinacionRequired, h.CreateCategoria)
		bd.PUT("/categorias/:id", h.AuthRequired, h.CoordinacionRequired, h.UpdateCategoria)
		bd.DELETE("/categorias/:id", h.AuthRequired, h.CoordinacionRequired, h.DeleteCategoria)
		bd.GET("/categorias/:id/locales", h.GetCategoriaLocales)
		bd.POST("/categorias/locales", h.AuthRequired, h.CoordinacionRequired, h.CreateCategoriaLocal)
		bd.DELETE("/categorias/locales", h.AuthRequired, h.CoordinacionRequired, h.DeleteCategoriaLocal)

		bd.GET("/clientes", h.GetClientes)
		bd.GET("/clientes/:id", h.GetClienteByID)
		bd.POST("/clientes", h.CreateCliente)
		bd.PATCH("/clientes/:id", h.PatchCliente)
		bd.DELETE("/clientes/:id", h.DeleteCliente)

		// Cuenta del cliente: cargos (lo que debe), abonos (lo que entrega) y su reparto.
		bd.GET("/clientes/:id/cuenta", h.AuthRequired, h.GetCuentaCliente)
		bd.POST("/clientes/:id/cargos", h.AuthRequired, h.PostCargoCliente)
		bd.POST("/clientes/:id/cargos/lote", h.AuthRequired, h.PostCargosClienteLote)
		bd.POST("/clientes/:id/cobros", h.AuthRequired, h.PostCobroCliente)
		bd.POST("/clientes/:id/abonos", h.AuthRequired, h.PostAbonoCliente)
		bd.POST("/clientes/:id/ajustes", h.AuthRequired, h.GerenciaRequired, h.PostAjusteCliente)
		bd.POST("/clientes/:id/abonos/:codigo_pago/aplicaciones", h.AuthRequired, h.PostAplicacionesAbono)
		bd.POST("/cargos/:id/anular", h.AuthRequired, h.GerenciaRequired, h.PostAnularCargo)
		bd.GET("/cuentas/deudores", h.AuthRequired, h.GetDeudores)

		bd.GET("/servicios", h.GetServiciosPG)
		bd.GET("/servicios/:id", h.GetServicioPGByID)
		bd.POST("/servicios", h.CreateServicio)
		bd.PATCH("/servicios/:id", h.UpdateServicio)
		bd.DELETE("/servicios/:id", h.DeleteServicio)
		bd.POST("/servicios/local/:id", h.ActivarServicioEnLocal)
		bd.PATCH("/servicios/:id/local/:local_id/paciente-nuevo", h.AuthRequired, h.PatchServicioVisiblePacienteNuevoLocal)

		bd.GET("/combos", h.GetCombosPG)
		bd.GET("/combos/:id", h.GetComboPGByID)
		bd.POST("/combos", h.AuthRequired, h.CoordinacionRequired, h.CreateComboPG)
		bd.PATCH("/combos/:id", h.AuthRequired, h.CoordinacionRequired, h.PatchComboPG)
		bd.DELETE("/combos/:id", h.AuthRequired, h.CoordinacionRequired, h.DeleteComboPG)
		bd.PUT("/combos/:id/locales", h.AuthRequired, h.CoordinacionRequired, h.PutComboLocalesPG)
		bd.PUT("/combos/:id/servicios", h.AuthRequired, h.CoordinacionRequired, h.PutComboServiciosPG)
		bd.POST("/combos/:id/imagen/upload-url", h.AuthRequired, h.CoordinacionRequired, h.PostComboImagenUploadURL)
		bd.PUT("/combos/:id/imagen", h.AuthRequired, h.CoordinacionRequired, h.PutComboImagen)
		bd.DELETE("/combos/:id/imagen", h.AuthRequired, h.CoordinacionRequired, h.DeleteComboImagen)

		bd.GET("/paquetes", h.GetPaquetes)
		bd.GET("/paquetes/:id", h.GetPaqueteByID)
		bd.POST("/paquetes", h.AuthRequired, h.CoordinacionRequired, h.CreatePaquete)
		bd.PATCH("/paquetes/:id", h.AuthRequired, h.CoordinacionRequired, h.PatchPaquete)
		bd.PATCH("/paquetes/:id/visibilidad", h.AuthRequired, h.CoordinacionRequired, h.PatchPaqueteVisibilidad)
		bd.DELETE("/paquetes/:id", h.AuthRequired, h.CoordinacionRequired, h.DeletePaquete)
		bd.POST("/paquetes/:id/imagen/upload-url", h.AuthRequired, h.CoordinacionRequired, h.PostPaqueteImagenUploadURL)
		bd.PUT("/paquetes/:id/imagen", h.AuthRequired, h.CoordinacionRequired, h.PutPaqueteImagen)
		bd.DELETE("/paquetes/:id/imagen", h.AuthRequired, h.CoordinacionRequired, h.DeletePaqueteImagen)

		bd.GET("/locales", h.GetLocales)
		bd.GET("/locales/:id", h.GetLocalById)
		bd.GET("/locales/horarios", h.GetHorariosByLocal)
		bd.POST("/locales/horarios", h.CreateHorarioByLocal)
		bd.GET("/locales/horarios/:id", h.GetHorarioByID)
		bd.PATCH("/locales/horarios/:id", h.PatchHorario)
		bd.DELETE("/locales/horarios/:id", h.DeleteHorario)
		bd.POST("/locales", h.PostLocal)
		bd.PATCH("/locales/:id", h.PatchLocal)
		bd.PUT("/locales/:id/espacios", h.AuthRequired, h.GerenciaRequired, h.PutLocalEspacios)
		bd.DELETE("/locales/:id", h.DeleteLocal)

		bd.GET("/notificaciones/reservas", h.AuthRequired, h.GetNotificacionesReservasPG)
		bd.PATCH("/notificaciones/reservas/leer", h.PatchNotificacionesReservasLeidasPG)
		bd.PATCH("/notificaciones/reservas/:id/leer", h.PatchNotificacionReservaLeidaPG)

		bd.GET("/reservas", h.GetReservasSimplePG)
		bd.GET("/reservas/resumen", h.AuthRequired, h.GetReservasResumenPG)
		bd.GET("/reservas/:id", h.AuthRequired, h.GetReservaPGByID)
		bd.GET("/reservas/por-vincular", h.AuthRequired, h.GetReservasPorVincular)
		bd.GET("/reservas/:id/sugerencias-cliente", h.AuthRequired, h.GetSugerenciasClienteReserva)
		bd.PATCH("/reservas/:id/cliente", h.AuthRequired, h.PatchReservaCliente)
		bd.PATCH("/reservas/notificar", h.AuthRequired, h.PatchReservaNotificadoPG)
		bd.DELETE("/reservas/:id", h.AuthRequired, h.DeleteReservaPG)
		bd.GET("/reservas/calendario", h.GetReservasPG)
		// POST y GET quedan publicos: el formulario de reserva del sitio los usa sin token.
		bd.POST("/reservas", h.PostReservaPG)
		bd.PATCH("/reservas", h.AuthRequired, h.PatchReservaPG)
		bd.PATCH("/reservas/estado", h.AuthRequired, h.PatchReservaEstadoPG)
		bd.POST("/reservas/:id/atencion", h.AuthRequired, h.PostAtencion)
		bd.GET("/atenciones", h.AuthRequired, h.GetAtenciones)
		bd.GET("/atenciones/jornada", h.AuthRequired, h.GetJornadaAtenciones)
		bd.GET("/atenciones/jornada/resumen", h.AuthRequired, h.GetResumenJornadaAtenciones)
		bd.GET("/atenciones/calendario-personal", h.AuthRequired, h.GetCalendarioPersonalAtenciones)
		bd.GET("/atenciones/calendario-consumo", h.AuthRequired, h.GetCalendarioConsumoAtenciones)
		bd.GET("/atenciones/seguimiento", h.AuthRequired, h.GetSeguimientoAtenciones)
		bd.GET("/atenciones/seguimiento/resumen", h.AuthRequired, h.GetResumenSeguimientoAtenciones)
		bd.GET("/atenciones/:id", h.AuthRequired, h.GetAtencion)
		bd.PUT("/atenciones/:id", h.AuthRequired, h.PutAtencion)
		bd.POST("/atenciones/:id/desactivar", h.AuthRequired, h.PostDesactivarAtencion)
		bd.GET("/personal/sugerencias", h.AuthRequired, h.GetPersonalSugerencias)
		bd.GET("/atenciones/insumos-sugeridos", h.AuthRequired, h.GetInsumosSugeridos)

		bd.GET("/pagos", h.AuthRequired, h.GetPagos)
		bd.GET("/pagos/resumen", h.AuthRequired, h.AdminSysRequired, h.GetResumenPagos)
		bd.GET("/pagos/ventas-detalle", h.AuthRequired, h.AdminSysRequired, h.GetVentasDetalle)
		bd.GET("/pagos/:codigo_pago", h.AuthRequired, h.GetPagoByCodigo)
		bd.POST("/pagos", h.AuthRequired, h.CreatePago)
		bd.PATCH("/pagos/:codigo_pago", h.AuthRequired, h.PatchPago)
		bd.DELETE("/pagos/:codigo_pago", h.AuthRequired, h.DeletePago)

		bd.GET("/planes", h.AuthRequired, h.GetPlanes)
		bd.GET("/planes/:id", h.AuthRequired, h.GetPlanByID)
		bd.POST("/planes", h.AuthRequired, h.GerenciaRequired, h.CreatePlan)
		bd.PATCH("/planes/:id", h.AuthRequired, h.GerenciaRequired, h.PatchPlan)
		bd.PATCH("/planes/:id/estado", h.AuthRequired, h.GerenciaRequired, h.PatchPlanEstado)
		bd.PATCH("/planes/:id/sesiones/:numero", h.AuthRequired, h.GerenciaRequired, h.MarcarSesionPlan)
		bd.POST("/planes/:id/cobrar", h.AuthRequired, h.GerenciaRequired, h.CobrarPlan)

		// Trastienda: inventario. Administrar items y categorias es de admin_sys o coordinacion.
		bd.GET("/inventario/items", h.AuthRequired, h.GetInventarioItems)
		bd.GET("/inventario/items/:id", h.AuthRequired, h.GetInventarioItemByID)
		bd.POST("/inventario/items", h.AuthRequired, h.CoordinacionRequired, h.CreateInventarioItem)
		bd.PATCH("/inventario/items/:id", h.AuthRequired, h.CoordinacionRequired, h.PatchInventarioItem)
		bd.DELETE("/inventario/items/:id", h.AuthRequired, h.CoordinacionRequired, h.DeleteInventarioItem)
		bd.POST("/inventario/items/:id/imagen/upload-url", h.AuthRequired, h.CoordinacionRequired, h.PostInventarioImagenUploadURL)
		bd.PUT("/inventario/items/:id/imagen", h.AuthRequired, h.CoordinacionRequired, h.PutInventarioImagen)
		bd.DELETE("/inventario/items/:id/imagen", h.AuthRequired, h.CoordinacionRequired, h.DeleteInventarioImagen)
		bd.GET("/inventario/movimientos", h.AuthRequired, h.GetInventarioMovimientos)
		bd.GET("/inventario/consumos", h.AuthRequired, h.GetInventarioConsumos)
		bd.GET("/inventario/consumos/resumen", h.AuthRequired, h.GetInventarioConsumosResumen)
		bd.GET("/inventario/consumos/empleados", h.AuthRequired, h.GetInventarioConsumosEmpleados)
		bd.POST("/inventario/ajustes", h.AuthRequired, h.GerenciaRequired, h.PostInventarioAjuste)
		bd.GET("/inventario/alertas", h.AuthRequired, h.GetInventarioAlertas)
		bd.GET("/inventario/categorias", h.AuthRequired, h.GetInventarioCategorias)
		bd.POST("/inventario/categorias", h.AuthRequired, h.CoordinacionRequired, h.PostInventarioCategoria)
		bd.PATCH("/inventario/categorias/:id", h.AuthRequired, h.CoordinacionRequired, h.PatchInventarioCategoria)
		bd.GET("/servicios/:id/insumos", h.AuthRequired, h.GetServicioInsumos)
		bd.PUT("/servicios/:id/insumos", h.AuthRequired, h.PutServicioInsumos)

		// Trastienda: compras
		bd.GET("/compras", h.AuthRequired, h.GerenciaRequired, h.GetCompras)
		bd.POST("/compras", h.AuthRequired, h.GerenciaRequired, h.PostCompra)
		bd.GET("/compras/:id", h.AuthRequired, h.GerenciaRequired, h.GetCompraByID)
		bd.PATCH("/compras/:id/anular", h.AuthRequired, h.CoordinacionRequired, h.PatchCompraAnular)

		// Trastienda: finanzas (solo admin_sys)
		bd.GET("/finanzas/movimientos", h.AuthRequired, h.AdminSysRequired, h.GetMovimientosFinancieros)
		bd.POST("/finanzas/movimientos", h.AuthRequired, h.AdminSysRequired, h.PostMovimientoFinanciero)
		bd.PATCH("/finanzas/movimientos/:id", h.AuthRequired, h.AdminSysRequired, h.PatchMovimientoFinanciero)
		bd.PATCH("/finanzas/movimientos/:id/estado", h.AuthRequired, h.AdminSysRequired, h.PatchMovimientoFinancieroEstado)
		bd.DELETE("/finanzas/movimientos/:id", h.AuthRequired, h.AdminSysRequired, h.DeleteMovimientoFinanciero)
		bd.GET("/finanzas/categorias", h.AuthRequired, h.AdminSysRequired, h.GetCategoriasFinancieras)
		bd.POST("/finanzas/categorias", h.AuthRequired, h.AdminSysRequired, h.PostCategoriaFinanciera)
		bd.PATCH("/finanzas/categorias/:id", h.AuthRequired, h.AdminSysRequired, h.PatchCategoriaFinanciera)
		bd.GET("/finanzas/flujo", h.AuthRequired, h.AdminSysRequired, h.GetFlujoFinanciero)
		bd.GET("/finanzas/gastos-fijos", h.AuthRequired, h.AdminSysRequired, h.GetGastosFijos)
		bd.POST("/finanzas/gastos-fijos", h.AuthRequired, h.AdminSysRequired, h.PostGastoFijo)
		bd.GET("/finanzas/gastos-fijos/proximos", h.AuthRequired, h.AdminSysRequired, h.GetGastosFijosProximos)
		bd.GET("/finanzas/gastos-fijos/pendientes", h.AuthRequired, h.AdminSysRequired, h.GetGastosFijosPendientes)
		bd.POST("/finanzas/gastos-fijos/pagar", h.AuthRequired, h.AdminSysRequired, h.PostPagarGastosFijos)
		bd.POST("/finanzas/gastos-fijos/generar", h.AdminSysOrJobSecret, h.PostGenerarGastosFijos)
		bd.PATCH("/finanzas/gastos-fijos/:id", h.AuthRequired, h.AdminSysRequired, h.PatchGastoFijo)
		bd.DELETE("/finanzas/gastos-fijos/:id", h.AuthRequired, h.AdminSysRequired, h.DeleteGastoFijo)
		// Recursos Humanos (solo admin_sys, salvo el reporte de atenciones)
		bd.GET("/rrhh/empleados", h.AuthRequired, h.AdminSysRequired, h.GetEmpleados)
		bd.POST("/rrhh/empleados", h.AuthRequired, h.AdminSysRequired, h.PostEmpleado)
		bd.GET("/rrhh/empleados/:id", h.AuthRequired, h.AdminSysRequired, h.GetEmpleadoByID)
		bd.PATCH("/rrhh/empleados/:id", h.AuthRequired, h.AdminSysRequired, h.PatchEmpleado)
		bd.POST("/rrhh/empleados/:id/foto/upload-url", h.AuthRequired, h.AdminSysRequired, h.PostEmpleadoFotoUploadURL)
		bd.PUT("/rrhh/empleados/:id/foto", h.AuthRequired, h.AdminSysRequired, h.PutEmpleadoFoto)
		bd.DELETE("/rrhh/empleados/:id/foto", h.AuthRequired, h.AdminSysRequired, h.DeleteEmpleadoFoto)
		bd.GET("/rrhh/adelantos", h.AuthRequired, h.AdminSysRequired, h.GetAdelantos)
		bd.POST("/rrhh/adelantos", h.AuthRequired, h.AdminSysRequired, h.PostAdelanto)
		bd.DELETE("/rrhh/adelantos/:id", h.AuthRequired, h.AdminSysRequired, h.DeleteAdelanto)
		bd.GET("/rrhh/planillas", h.AuthRequired, h.AdminSysRequired, h.GetPlanillas)
		bd.POST("/rrhh/planillas", h.AuthRequired, h.AdminSysRequired, h.PostPlanilla)
		bd.GET("/rrhh/planillas/pendientes", h.AuthRequired, h.AdminSysRequired, h.GetPlanillasPendientes)
		bd.POST("/rrhh/planillas/generar", h.AdminSysOrJobSecret, h.PostGenerarPlanillas)
		bd.GET("/rrhh/planillas/:id", h.AuthRequired, h.AdminSysRequired, h.GetPlanillaByID)
		bd.PATCH("/rrhh/planillas/:id", h.AuthRequired, h.AdminSysRequired, h.PatchPlanilla)
		bd.PATCH("/rrhh/planillas/:id/pagar", h.AuthRequired, h.AdminSysRequired, h.PatchPlanillaPagar)
		bd.PATCH("/rrhh/planillas/:id/anular", h.AuthRequired, h.AdminSysRequired, h.PatchPlanillaAnular)
		bd.GET("/rrhh/tipos-bono", h.AuthRequired, h.AdminSysRequired, h.GetTiposBono)
		bd.POST("/rrhh/tipos-bono", h.AuthRequired, h.AdminSysRequired, h.PostTipoBono)
		bd.PATCH("/rrhh/tipos-bono/:id", h.AuthRequired, h.AdminSysRequired, h.PatchTipoBono)
		// Productividad del personal (sin sueldos ni dinero): tambien lo ve coordinacion.
		bd.GET("/rrhh/reportes/atenciones", h.AuthRequired, h.CoordinacionRequired, h.GetReporteAtencionesRRHH)
		bd.GET("/rrhh/reportes/servicios-personal", h.AuthRequired, h.CoordinacionRequired, h.GetServiciosPersonalRRHH)
		bd.GET("/rrhh/reportes/servicios", h.AuthRequired, h.CoordinacionRequired, h.GetRankingServiciosRRHH)
		bd.GET("/rrhh/reportes/atenciones-persona", h.AuthRequired, h.CoordinacionRequired, h.GetAtencionesPersonaRRHH)
		bd.GET("/reportes/financiero", h.AuthRequired, h.AdminSysRequired, h.GetReporteFinanciero)
		bd.GET("/reportes/clientes", h.AuthRequired, h.AdminSysRequired, h.GetReporteClientes)
		bd.GET("/reportes/clientes/detalle", h.AuthRequired, h.AdminSysRequired, h.GetReporteClientesDetalle)
		// Reportes periodicos (diario, semanal, mensual) en PDF y JSON por correo.
		bd.GET("/reportes/periodicos/archivos", h.AuthRequired, h.AdminSysRequired, h.GetArchivosReportePeriodico)
		bd.POST("/reportes/periodicos/enviar", h.AuthRequired, h.AdminSysRequired, h.PostEnviarReportePeriodico)
		bd.GET("/reportes/periodicos/envios", h.AuthRequired, h.AdminSysRequired, h.GetEnviosReportes)
		bd.GET("/reportes/periodicos/estado", h.AuthRequired, h.AdminSysRequired, h.GetEstadoReportes)
		bd.POST("/reportes/periodicos/ejecutar", h.AdminSysOrJobSecret, h.PostEjecutarReportesProgramados)

		// Parametros del sistema: lectura para cualquier usuario autenticado, escritura solo admin_sys.
		bd.GET("/configuracion/publica", h.GetConfiguracionPublica)
		bd.GET("/configuracion", h.AuthRequired, h.GetConfiguracion)
		bd.PATCH("/configuracion", h.AuthRequired, h.AdminSysRequired, h.PatchConfiguracion)
	}

	// Admin
	admin := r.Group("/admin")
	{
		admin.POST("/importar", h.ImportarCatalogo)
	}

	return r
}
