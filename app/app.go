package app

import (
	"context"
	"log"
	"time"

	"atrevida-agenda-api/config"
	"atrevida-agenda-api/db"
	"atrevida-agenda-api/docs"
	"atrevida-agenda-api/handlers"
	repository "atrevida-agenda-api/repositories"
	pgsqlrepo "atrevida-agenda-api/repositories/pgsql"
	"atrevida-agenda-api/router"
	"atrevida-agenda-api/services"

	"github.com/gin-gonic/gin"
	"github.com/jmoiron/sqlx"
)

const (
	Name    = "Atrevida Fit - Agenda API"
	Version = "v0.1"
)

// Jobs son los procesos que un disparador externo (EventBridge Scheduler) invoca directo, sin pasar por HTTP.
type Jobs struct {
	// Reportes envia los reportes periodicos de las 22:00.
	Reportes *services.ReportesEnvioService
	// AlertasStock revisa el bajo stock y avisa lo nuevo (red de seguridad por si el stock cambio sin pasar por la API).
	AlertasStock *services.AlertasStockService
}

// Build initializes config, dependencies, handlers and the HTTP router.
func Build() (*gin.Engine, error) {
	router, _, err := BuildConJobs()
	return router, err
}

// BuildConJobs es Build mas los jobs que el Lambda atiende como eventos directos.
func BuildConJobs() (*gin.Engine, *Jobs, error) {
	config.Load()
	configureSwagger()

	pgDB, err := db.Connect(config.App)
	if err != nil {
		return nil, nil, err
	}

	authRepo := pgsqlrepo.NewAuthRepo(pgDB)
	categoriasPGRepo := pgsqlrepo.NewCategoriasRepo(pgDB)
	clientesPGRepo := pgsqlrepo.NewClientesRepo(pgDB)
	localesHorariosPGRepo := pgsqlrepo.NewLocalesHorariosRepo(pgDB)
	serviciosPGRepo := pgsqlrepo.NewServiciosRepo(pgDB)
	combosPGRepo := pgsqlrepo.NewCombosRepo(pgDB)
	paquetesPGRepo := pgsqlrepo.NewPaquetesRepo(pgDB)
	reservasPGRepo := pgsqlrepo.NewReservasRepo(pgDB)
	localesPGRepo := pgsqlrepo.NewLocalesRepo(pgDB)
	pagosPGRepo := pgsqlrepo.NewPagosRepo(pgDB)
	planesPGRepo := pgsqlrepo.NewPlanesRepo(pgDB)
	configuracionRepo := pgsqlrepo.NewConfiguracionRepo(pgDB)
	inventarioRepo := pgsqlrepo.NewInventarioRepo(pgDB)
	finanzasRepo := pgsqlrepo.NewFinanzasRepo(pgDB)

	authService := services.NewAuthService(authRepo, config.App.Auth.TokenSecret, config.App.Auth.TokenTTL)
	categoriasPGService := services.NewCategoriasService(categoriasPGRepo)
	clientesPGService := services.NewClientesService(clientesPGRepo)
	localesHorariosPGService := services.NewLocalesHorariosService(localesHorariosPGRepo)
	serviciosPGService := services.NewServiciosPGService(serviciosPGRepo)
	combosPGService := services.NewCombosService(combosPGRepo)
	combosPGService.Storage = services.NewSupabaseStorage(
		config.App.Storage.SupabaseURL, config.App.Storage.SecretKey, config.App.Storage.Bucket,
	)
	paquetesPGService := services.NewPaquetesService(paquetesPGRepo)
	paquetesPGService.Storage = services.NewSupabaseStorage(
		config.App.Storage.SupabaseURL, config.App.Storage.SecretKey, config.App.Storage.Bucket,
	)
	configuracionService := services.NewConfiguracionService(configuracionRepo)
	inventarioService := services.NewInventarioService(inventarioRepo, configuracionService)
	// Imagenes en S3 (inventario y fotos del personal): sin S3_BUCKET el Storage queda nil y los endpoints de imagen responden 503.
	s3Storage, err := services.NewS3Storage(
		context.Background(), config.App.S3.Bucket, config.App.S3.Region, config.App.S3.PublicBaseURL,
	)
	if err != nil {
		log.Printf("[S3] almacenamiento de imagenes deshabilitado: %v", err)
		s3Storage = nil
	}
	if s3Storage != nil {
		inventarioService.Storage = s3Storage
	}
	inventarioConsumo := services.NewInventarioConsumo(inventarioRepo, configuracionService)
	finanzasService := services.NewFinanzasService(finanzasRepo, configuracionService)
	finanzasService.AlCambiarStock = inventarioService.RefrescarAlertas
	configuracionService.AlCambiarDisponibilidad = func() { inventarioService.RefrescarAlertas(nil) }
	gastosFijosService := services.NewGastosFijosService(finanzasRepo, configuracionService, finanzasService)
	reporteFinancieroService := services.NewReporteFinancieroService(finanzasRepo, inventarioRepo, gastosFijosService, configuracionService)
	rrhhService := services.NewRRHHService(pgsqlrepo.NewRRHHRepo(pgDB), configuracionService)
	atencionesService := services.NewAtencionesService(pgsqlrepo.NewAtencionesRepo(pgDB), configuracionService)
	if s3Storage != nil {
		rrhhService.Storage = s3Storage
	}
	reporteFinancieroService.Planillas = rrhhService

	// Sesiones de plan marcadas a mano descuentan insumos en la misma transaccion (RN-18).
	planesPGRepo.ConsumoSesion = func(tx *sqlx.Tx, servicioID, localID, planMovimientoID int) error {
		return inventarioConsumo.ConsumirSesionPlan(tx, servicioID, localID, planMovimientoID, repository.ConsumoActor{})
	}

	reservasPGService := services.NewReservasPGService(reservasPGRepo, serviciosPGRepo)
	reservasPGService.SetInventarioConsumo(inventarioConsumo)
	reservasPGService.SetConfiguracion(configuracionService)
	reservasPGService.SetPlanes(planesPGRepo)
	reservasVinculoRepo := pgsqlrepo.NewReservasVinculoRepo(pgDB)
	reservasPGService.SetClientes(reservasVinculoRepo)
	localesPGService := services.NewLocalesService(localesPGRepo)
	pagosPGService := services.NewPagosService(pagosPGRepo)
	pagosPGService.Config = configuracionService
	cuentaService := services.NewCuentaService(pgsqlrepo.NewCuentaRepo(pgDB))
	cuentaService.Config = configuracionService
	planesPGService := services.NewPlanesService(planesPGRepo, combosPGRepo)

	h := handlers.NewContainer(
		authService,
		categoriasPGService,
		clientesPGService,
		localesHorariosPGService,
		serviciosPGService,
		combosPGService,
		paquetesPGService,
		reservasPGService,
		localesPGService,
		pagosPGService,
		planesPGService,
	)
	h.Turnstile = &services.TurnstileVerifier{
		Secret:           config.App.Turnstile.SecretKey,
		AllowedHostnames: config.App.Turnstile.AllowedHostnames,
		Action:           "reservation_create",
		Disabled:         config.App.Turnstile.Disabled,
	}
	if config.App.Turnstile.Disabled {
		log.Println("[turnstile] DESACTIVADO (TURNSTILE_DISABLED=true): las reservas publicas no se verifican. Solo para desarrollo local.")
	} else if config.App.Turnstile.SecretKey == "" || len(config.App.Turnstile.AllowedHostnames) == 0 {
		log.Println("[turnstile] falta TURNSTILE_SECRET_KEY o TURNSTILE_ALLOWED_HOSTNAMES: las reservas publicas se rechazaran (503).")
	}
	h.Cuenta = cuentaService
	h.ReservasVinculo = services.NewReservasVinculoService(reservasVinculoRepo)
	h.Configuracion = configuracionService
	h.Inventario = inventarioService
	h.Finanzas = finanzasService
	h.GastosFijos = gastosFijosService
	h.ReporteFinanciero = reporteFinancieroService
	reporteClientesService := services.NewReporteClientesService(pgsqlrepo.NewReporteClientesRepo(pgDB), configuracionService)
	h.ReporteClientes = reporteClientesService

	// Reportes periodicos en PDF y JSON por correo (job de las 22:00 y panel).
	// Lee todo en una transaccion; antes pone al dia gastos fijos y planillas vencidas, como el reporte del panel.
	reportesPeriodicos := services.NewReportesPeriodicosService(pgsqlrepo.NewReportesDatosRepo(pgDB), configuracionService)
	reportesPeriodicos.PonerAlDia = []func() (int, error){gastosFijosService.GenerarHoy, rrhhService.GenerarHoy}
	reportesEnvio := services.NewReportesEnvioService(reportesPeriodicos, pgsqlrepo.NewReportesEnviadosRepo(pgDB))
	correo := &services.SMTPCorreo{Config: services.ConfigCorreo{
		Host: config.App.Correo.Host, Puerto: config.App.Correo.Port, Usuario: config.App.Correo.User,
		Clave: config.App.Correo.Password, Remitente: config.App.Correo.From,
	}}
	reportesEnvio.Correo = correo
	reportesEnvio.Destinatarios = config.App.Reportes.Destino
	reportesEnvio.Habilitado = config.App.Reportes.Habilitado
	reportesEnvio.Ubicacion = func() *time.Location {
		cfg, err := configuracionService.Snapshot()
		if err != nil {
			return time.FixedZone("America/La_Paz", -4*3600)
		}
		return cfg.Ubicacion()
	}
	h.ReportesEnvio = reportesEnvio

	// Aviso por correo la primera vez que un item baja de su stock minimo (no se repite hasta que se reponga).
	alertasStock := services.NewAlertasStockService(inventarioRepo, pgsqlrepo.NewAlertasStockRepo(pgDB))
	alertasStock.Correo = correo
	alertasStock.Destinatarios = config.App.Reportes.Destino
	alertasStock.Habilitado = config.App.Reportes.AlertasStock
	h.AlertasStock = alertasStock
	h.RRHH = rrhhService
	h.Atenciones = atencionesService
	h.JobSecret = config.App.Jobs.Secret

	return router.Setup(h), &Jobs{Reportes: reportesEnvio, AlertasStock: alertasStock}, nil
}

func configureSwagger() {
	docs.SwaggerInfo.Title = Name
	docs.SwaggerInfo.Version = Version
	docs.SwaggerInfo.Description = "API REST para reservas, servicios, combos y administracion de Atrevida Fit."
	docs.SwaggerInfo.BasePath = "/"
	docs.SwaggerInfo.Schemes = []string{"http", "https"}
}
