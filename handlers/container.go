package handlers

import (
	"atrevida-agenda-api/services"
)

type Container struct {
	Auth              *services.AuthService
	CategoriasPG      *services.CategoriasService
	ClientesPG        *services.ClientesService
	LocalesHorariosPG *services.LocalesHorariosService
	ServiciosPG       *services.ServiciosPGService
	CombosPG          *services.CombosService
	PaquetesPG        *services.PaquetesService
	ReservasPG        *services.ReservasPGService
	// ReservasVinculo enlaza reservas con clientes registrados (reservas por vincular).
	ReservasVinculo *services.ReservasVinculoService
	LocalesPG       *services.LocalesService
	PagosPG         *services.PagosService
	PlanesPG        *services.PlanesService
	// Cuenta maneja cargos, abonos y aplicaciones de la cuenta del cliente.
	Cuenta *services.CuentaService

	// Trastienda: inventario y finanzas
	Configuracion     *services.ConfiguracionService
	Inventario        *services.InventarioService
	Finanzas          *services.FinanzasService
	GastosFijos       *services.GastosFijosService
	ReporteFinanciero *services.ReporteFinancieroService
	ReporteClientes   *services.ReporteClientesService
	// ReportesEnvio genera los reportes periodicos (PDF y JSON) y los envia por correo.
	ReportesEnvio *services.ReportesEnvioService
	// AlertasStock avisa por correo cuando un item pasa a bajo stock (una vez hasta que se reponga).
	AlertasStock *services.AlertasStockService
	RRHH         *services.RRHHService
	Atenciones    *services.AtencionesService
	// JobSecret permite al job diario generar gastos fijos sin token de usuario.
	JobSecret string
	// Turnstile valida el captcha del formulario publico de reservas (peticiones sin token de usuario).
	Turnstile *services.TurnstileVerifier
}

func NewContainer(
	auth *services.AuthService,
	categoriasPG *services.CategoriasService,
	clientesPG *services.ClientesService,
	localesHorariosPG *services.LocalesHorariosService,
	serviciosPG *services.ServiciosPGService,
	combosPG *services.CombosService,
	paquetesPG *services.PaquetesService,
	reservasPG *services.ReservasPGService,
	localesPG *services.LocalesService,
	pagosPG *services.PagosService,
	planesPG *services.PlanesService,
) *Container {
	return &Container{
		Auth:              auth,
		CategoriasPG:      categoriasPG,
		ClientesPG:        clientesPG,
		LocalesHorariosPG: localesHorariosPG,
		ServiciosPG:       serviciosPG,
		CombosPG:          combosPG,
		PaquetesPG:        paquetesPG,
		ReservasPG:        reservasPG,
		LocalesPG:         localesPG,
		PagosPG:           pagosPG,
		PlanesPG:          planesPG,
	}
}
