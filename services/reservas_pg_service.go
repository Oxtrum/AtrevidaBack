package services

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"atrevida-agenda-api/internal/telefono"
	"atrevida-agenda-api/models"
	repository "atrevida-agenda-api/repositories"
	pgsqlrepo "atrevida-agenda-api/repositories/pgsql"

	"github.com/jmoiron/sqlx"
)

type ReservasPGService struct {
	repo          repository.ReservasPGRepository
	serviciosRepo repository.ServiciosRepository
	// consumo conecta con el inventario (insumos por servicio). Opcional: si es nil
	// las reservas funcionan igual que antes, sin avisos ni descuentos de stock.
	consumo *InventarioConsumo
	// clientes enlaza las reservas con clientes registrados. Opcional: si es nil no se valida ni se vincula.
	clientes ReservaClientes
	// config da el momento en que avanza la sesion de un paquete. Opcional: sin ella es al completar la reserva.
	config *ConfiguracionService
	// planes da la cobranza de un paquete. Opcional: sin el no se exige que este pagado.
	planes PlanesCobranza
}

// PlanesCobranza es lo que la reserva necesita saber del pago de un paquete.
type PlanesCobranza interface {
	EstadoCobranza(planID int) (string, error)
}

// ReservaClientes es lo que la reserva necesita saber de los clientes registrados.
type ReservaClientes interface {
	// IDsPorTelefono devuelve los clientes cuyo telefono E.164 es exactamente ese.
	IDsPorTelefono(e164 string) ([]int, error)
	// Existe indica si el cliente existe.
	Existe(id int) (bool, error)
}

// SetClientes habilita el enlace de reservas con clientes registrados (ver reservas_cliente.go).
func (s *ReservasPGService) SetClientes(c ReservaClientes) { s.clientes = c }

// SetInventarioConsumo habilita la integracion con inventario (ver inventario_consumo.go).
func (s *ReservasPGService) SetInventarioConsumo(c *InventarioConsumo) { s.consumo = c }

// SetConfiguracion habilita los parametros editables (hoy: cuando avanza la sesion de un paquete).
func (s *ReservasPGService) SetConfiguracion(c *ConfiguracionService) { s.config = c }

// SetPlanes habilita la regla de uso del paquete segun su pago (parametro paquetes.usar_desde).
func (s *ReservasPGService) SetPlanes(p PlanesCobranza) { s.planes = p }

// validarPaqueteUsable rechaza imputar una reserva a un paquete sin pagar cuando el parametro pide PAGADO. Con CUENTA
// (por defecto) el paquete se usa apenas se vende, aunque quede debiendo.
func (s *ReservasPGService) validarPaqueteUsable(planID int) error {
	if s.config == nil || s.planes == nil {
		return nil
	}
	cfg, err := s.config.Snapshot()
	if err != nil || cfg.UsarPaqueteDesde != "PAGADO" {
		return nil
	}
	cobranza, err := s.planes.EstadoCobranza(planID)
	if err != nil {
		return err
	}
	if cobranza != "PAGADO" {
		return errors.New("el paquete todavía no está pagado: se puede usar cuando esté pagado")
	}
	return nil
}

// sesionPaqueteAlAgendar dice si el parametro pide consumir la sesion del paquete al agendar y no al completar.
func (s *ReservasPGService) sesionPaqueteAlAgendar() bool {
	if s.config == nil {
		return false
	}
	cfg, err := s.config.Snapshot()
	return err == nil && cfg.SesionPaqueteEnEstado == "AGENDADO"
}

func NewReservasPGService(repo repository.ReservasPGRepository, serviciosRepo *pgsqlrepo.ServiciosRepo) *ReservasPGService {
	return &ReservasPGService{
		repo:          repo,
		serviciosRepo: serviciosRepo,
	}
}

// GET

type FiltroReservasPG struct {
	Context            context.Context
	Local              string
	Fecha              string
	FechaDesde         string
	FechaHasta         string
	Cliente            string
	NumeroTelefono     string
	ServicioSolicitado string
	ServicioConfirmado string
	Estado             string
	Tipo               string
	Reservados         *bool
}

func (s *ReservasPGService) GetReservasFiltradas(f FiltroReservasPG) ([]models.LocalReservas, error) {

	if f.Cliente != "" {
		soloOcupados := true
		f.Reservados = &soloOcupados
	}
	if f.NumeroTelefono != "" {
		soloOcupados := true
		f.Reservados = &soloOcupados
	}
	if f.ServicioSolicitado != "" {
		soloOcupados := true
		f.Reservados = &soloOcupados
	}
	if f.ServicioConfirmado != "" {
		soloOcupados := true
		f.Reservados = &soloOcupados
	}

	if f.Reservados != nil && !*f.Reservados {
		desde, hasta := getRangoTiempoDisp(f.FechaDesde, f.FechaHasta)
		return s.getEspaciosDisponibles(f, desde, hasta)
	}

	filtro := repository.FiltroReservasPG{
		Context:            f.Context,
		LocalNombre:        f.Local,
		Cliente:            f.Cliente,
		NumeroTelefono:     f.NumeroTelefono,
		ServicioSolicitado: f.ServicioSolicitado,
		ServicioConfirmado: f.ServicioConfirmado,
		SoloActivas:        true,
	}

	if f.Tipo != "" {
		filtro.TipoEspacio = tipoNombreALetra(f.Tipo)
	}
	if f.Fecha != "" {
		t, err := time.Parse("2006-01-02", f.Fecha)
		if err != nil {
			return nil, fmt.Errorf("formato de fecha inválido, use YYYY-MM-DD")
		}
		filtro.Fecha = &t
	}
	if f.FechaDesde != "" {
		t, err := time.Parse("2006-01-02", f.FechaDesde)
		if err != nil {
			return nil, fmt.Errorf("formato de fecha_desde inválido, use YYYY-MM-DD")
		}
		filtro.FechaDesde = &t
	}
	if f.FechaHasta != "" {
		t, err := time.Parse("2006-01-02", f.FechaHasta)
		if err != nil {
			return nil, fmt.Errorf("formato de fecha_hasta inválido, use YYYY-MM-DD")
		}
		filtro.FechaHasta = &t
	}

	reservas, err := s.repo.GetReservas(filtro)
	if err != nil {
		return nil, err
	}

	if f.Reservados != nil && *f.Reservados {
		filtradas := filterReservasOcupadasPorEstado(reservas, f.Estado)
		expandidas := transformReservasEnSlots(filtradas)
		return pgsqlrepo.BuildJerarquia(expandidas), nil
	}

	desdeStr, hastaStr := f.FechaDesde, f.FechaHasta
	if f.Fecha != "" {
		desdeStr = f.Fecha
		hastaStr = f.Fecha
	}
	desde, hasta := getRangoTiempoDisp(desdeStr, hastaStr)

	return s.getCalendarioCompleto(f, desde, hasta, reservas)
}

// getCalendarioCompleto genera todos los slots libres del rango y luego agrega reservas
func (s *ReservasPGService) getCalendarioCompleto(
	f FiltroReservasPG,
	desde, hasta time.Time,
	reservasDB []models.ReservaPGCompleta,
) ([]models.LocalReservas, error) {

	capacidades, err := s.repo.GetCapacidades(f.Local)
	if err != nil {
		return nil, err
	}

	reservasExpandidas := transformReservasEnSlots(filterReservasQueOcupanCapacidad(reservasDB))
	reservasExpandidasFiltradas := transformReservasEnSlots(filterReservasPorEstado(reservasDB, f.Estado))

	// Indexar ocupados
	type slotIdx struct {
		local string
		fecha string
		tipo  string
		hora  string // hora_desde del slot
	}
	ocupadosIdx := map[slotIdx][]models.ReservaPGCompleta{}
	for _, rv := range reservasExpandidas {
		key := slotIdx{
			local: rv.LocalNombre,
			fecha: rv.Fecha.Format("2006-01-02"),
			tipo:  strings.ToUpper(rv.TipoEspacio),
			hora:  rv.HoraDesde,
		}
		ocupadosIdx[key] = append(ocupadosIdx[key], rv)
	}
	ocupadosFiltradosIdx := map[slotIdx][]models.ReservaPGCompleta{}
	for _, rv := range reservasExpandidasFiltradas {
		key := slotIdx{
			local: rv.LocalNombre,
			fecha: rv.Fecha.Format("2006-01-02"),
			tipo:  strings.ToUpper(rv.TipoEspacio),
			hora:  rv.HoraDesde,
		}
		ocupadosFiltradosIdx[key] = append(ocupadosFiltradosIdx[key], rv)
	}

	// Construir calendario completo
	var resultado []models.ReservaPGCompleta

	for _, cap := range capacidades {
		if f.Tipo != "" && !strings.EqualFold(cap.TipoEspacio, tipoNombreALetra(f.Tipo)) {
			continue
		}
		tipo := strings.ToUpper(cap.TipoEspacio)

		for d := desde; !d.After(hasta); d = d.AddDate(0, 0, 1) {
			slots := horarioLocal(cap.LocalNombre, d)
			fecha := d.Format("2006-01-02")

			for _, slot := range slots {
				key := slotIdx{
					local: cap.LocalNombre,
					fecha: fecha,
					tipo:  tipo,
					hora:  slot[0],
				}

				ocupadosEnSlot := ocupadosIdx[key]
				ocupadosVisiblesEnSlot := ocupadosFiltradosIdx[key]
				cantOcupados := len(ocupadosEnSlot)

				resultado = append(resultado, ocupadosVisiblesEnSlot...)

				libres := cap.Capacidad - cantOcupados
				for i := 0; i < libres; i++ {
					resultado = append(resultado, models.ReservaPGCompleta{
						ReservaPG: models.ReservaPG{
							LocalNombre: cap.LocalNombre,
							TipoEspacio: tipo,
							Fecha:       d,
							HoraDesde:   slot[0],
							HoraHasta:   slot[1],
							Cliente:     "", // libre
						},
					})
				}
			}
		}
	}

	return pgsqlrepo.BuildJerarquia(resultado), nil
}

// transformReservasEnSlots toma reservas con rango de tiempo arbitrario
func transformReservasEnSlots(reservas []models.ReservaPGCompleta) []models.ReservaPGCompleta {
	var resultado []models.ReservaPGCompleta

	for _, rv := range reservas {
		slots := partirEnSlots30(rv.HoraDesde, rv.HoraHasta)
		if len(slots) == 0 {
			// Si no se puede partir (horario inválido), lo dejamos tal cual
			resultado = append(resultado, rv)
			continue
		}
		for _, slot := range slots {
			entrada := rv // copia valor
			// Normalizar a HH:MM porque PG TIME puede traer segundos ("14:00:00").
			origHasta := rv.HoraHasta
			if len(origHasta) > 5 {
				origHasta = origHasta[:5]
			}
			entrada.HoraHastaOriginal = origHasta
			entrada.HoraDesde = slot[0]
			entrada.HoraHasta = slot[1]
			resultado = append(resultado, entrada)
		}
	}

	return resultado
}

// partirEnSlots30 divide un rango [desde, hasta] en bloques de 30 minutos.
func partirEnSlots30(desde, hasta string) [][2]string {
	parseHora := func(h string) (time.Time, error) {
		if len(h) > 5 {
			h = h[:5]
		}
		t, err := time.Parse("15:04", h)
		if err != nil {
			t, err = time.Parse("15:4", h)
		}
		return t, err
	}

	tDesde, err1 := parseHora(desde)
	tHasta, err2 := parseHora(hasta)
	if err1 != nil || err2 != nil {
		return nil
	}

	var slots [][2]string
	cur := tDesde
	for cur.Before(tHasta) {
		siguiente := cur.Add(30 * time.Minute)
		if siguiente.After(tHasta) {
			siguiente = tHasta
		}
		slots = append(slots, [2]string{
			fmt.Sprintf("%02d:%02d", cur.Hour(), cur.Minute()),
			fmt.Sprintf("%02d:%02d", siguiente.Hour(), siguiente.Minute()),
		})
		cur = siguiente
	}
	return slots
}

// getEspaciosDisponibles retorna solo los espacios libres como jerarquía.
func (s *ReservasPGService) getEspaciosDisponibles(f FiltroReservasPG, desde, hasta time.Time) ([]models.LocalReservas, error) {
	raw, err := s.getEspaciosLibresRaw(f, desde, hasta)
	if err != nil {
		return nil, err
	}
	return pgsqlrepo.BuildJerarquia(raw), nil
}

// getEspaciosLibresRaw calcula los slots libres y los devuelve como []ReservaPGCompleta,
func (s *ReservasPGService) getEspaciosLibresRaw(f FiltroReservasPG, desde, hasta time.Time) ([]models.ReservaPGCompleta, error) {
	capacidades, err := s.repo.GetCapacidades(f.Local)
	if err != nil {
		return nil, err
	}

	// reservas ocupadas en el rango para restar
	filtro := repository.FiltroReservasPG{
		LocalNombre: f.Local,
		SoloActivas: true,
		FechaDesde:  &desde,
		FechaHasta:  &hasta,
	}
	if f.Tipo != "" {
		filtro.TipoEspacio = tipoNombreALetra(f.Tipo)
	}

	ocupadas, err := s.repo.GetReservas(filtro)
	if err != nil {
		return nil, err
	}

	// indexar ocupados: localNombre → fecha → tipo → []{ horaDesde, horaHasta }
	type rangoHora struct{ desde, hasta string }
	ocupadosIdx := map[string]map[string]map[string][]rangoHora{}
	for _, rv := range ocupadas {
		if !reservaOcupaCapacidad(rv) {
			continue
		}
		local := rv.LocalNombre
		fecha := rv.Fecha.Format("2006-01-02")
		tipo := strings.ToUpper(rv.TipoEspacio)
		if ocupadosIdx[local] == nil {
			ocupadosIdx[local] = map[string]map[string][]rangoHora{}
		}
		if ocupadosIdx[local][fecha] == nil {
			ocupadosIdx[local][fecha] = map[string][]rangoHora{}
		}
		ocupadosIdx[local][fecha][tipo] = append(
			ocupadosIdx[local][fecha][tipo],
			rangoHora{rv.HoraDesde, rv.HoraHasta},
		)
	}

	// generar items disponibles por local, fecha, slot y tipo
	var resultado []models.ReservaPGCompleta
	for _, cap := range capacidades {
		if f.Tipo != "" && !strings.EqualFold(cap.TipoEspacio, tipoNombreALetra(f.Tipo)) {
			continue
		}
		for d := desde; !d.After(hasta); d = d.AddDate(0, 0, 1) {
			slots := horarioLocal(cap.LocalNombre, d)
			fecha := d.Format("2006-01-02")
			tipo := strings.ToUpper(cap.TipoEspacio)
			rangosOcupados := ocupadosIdx[cap.LocalNombre][fecha][tipo]

			for _, slot := range slots {
				// solapamiento: reserva.desde < slot.hasta AND reserva.hasta > slot.desde
				ocupados := 0
				for _, r := range rangosOcupados {
					if r.desde < slot[1] && r.hasta > slot[0] {
						ocupados++
					}
				}
				libres := cap.Capacidad - ocupados
				for i := 0; i < libres; i++ {
					resultado = append(resultado, models.ReservaPGCompleta{
						ReservaPG: models.ReservaPG{
							LocalNombre: cap.LocalNombre,
							TipoEspacio: tipo,
							Fecha:       d,
							HoraDesde:   slot[0],
							HoraHasta:   slot[1],
							Cliente:     "", // libre
						},
					})
				}
			}
		}
	}

	return resultado, nil
}

// horarioLocal retorna los slots de 30 min disponibles para un local y día dado.
func horarioLocal(local string, fecha time.Time) [][2]string {
	if fecha.Weekday() == time.Sunday {
		return nil
	}
	if fecha.Weekday() == time.Saturday {
		if strings.EqualFold(strings.TrimSpace(local), "PASEO ARANJUEZ") {
			return generarSlots30("08:00", "18:00")
		}
		return generarSlots30("08:00", "15:00")
	}
	return generarSlots30("08:00", "20:00")
}

// generarSlots30 produce pares [desde, hasta] de 30 min entre apertura y cierre.
func generarSlots30(apertura, cierre string) [][2]string {
	t, _ := time.Parse("15:04", apertura)
	fin, _ := time.Parse("15:04", cierre)
	var slots [][2]string
	for t.Before(fin) {
		siguiente := t.Add(30 * time.Minute)
		if siguiente.After(fin) {
			break
		}
		slots = append(slots, [2]string{
			fmt.Sprintf("%02d:%02d", t.Hour(), t.Minute()),
			fmt.Sprintf("%02d:%02d", siguiente.Hour(), siguiente.Minute()),
		})
		t = siguiente
	}
	return slots
}

func validarHorarioAtencion(local string, fecha time.Time, horaDesde, horaHasta string) error {
	if fecha.Weekday() == time.Sunday {
		return errors.New("horario fuera de atención: los domingos no hay atención")
	}

	apertura, _ := time.Parse("15:04", "08:00")
	cierreRaw := "20:00"
	if fecha.Weekday() == time.Saturday {
		cierreRaw = "15:00"
		if strings.EqualFold(strings.TrimSpace(local), "PASEO ARANJUEZ") {
			cierreRaw = "18:00"
		}
	}
	cierre, _ := time.Parse("15:04", cierreRaw)

	desde, err := parseHoraAtencion(horaDesde)
	if err != nil {
		return errors.New("hora_desde inválida")
	}
	hasta, err := parseHoraAtencion(horaHasta)
	if err != nil {
		return errors.New("hora_hasta inválida")
	}
	if !desde.Before(hasta) {
		return errors.New("hora_hasta debe ser posterior a hora_desde")
	}
	if desde.Before(apertura) || hasta.After(cierre) {
		return fmt.Errorf("horario fuera de atención para %s: atiende de 08:00 a %s", strings.TrimSpace(local), cierreRaw)
	}

	return nil
}

func parseHoraAtencion(hora string) (time.Time, error) {
	hora = strings.TrimSpace(hora)
	if len(hora) > 5 {
		hora = hora[:5]
	}
	t, err := time.Parse("15:04", hora)
	if err != nil {
		t, err = time.Parse("15:4", hora)
	}
	return t, err
}

// getRangoTiempoDisp aplica las reglas de defaulting de fechas para disponibles.
func getRangoTiempoDisp(desdeStr, hastaStr string) (time.Time, time.Time) {
	hoy := time.Now().Truncate(24 * time.Hour)

	if desdeStr == "" && hastaStr == "" {
		return hoy, hoy
	}

	if desdeStr != "" && hastaStr == "" {
		desde, err := time.Parse("2006-01-02", desdeStr)
		if err != nil {
			desde = hoy
		}
		return desde, desde.AddDate(0, 0, 2)
	}

	if desdeStr == "" && hastaStr != "" {
		hasta, err := time.Parse("2006-01-02", hastaStr)
		if err != nil {
			hasta = hoy
		}
		// max(hoy, hasta - 2 días)
		candidato := hasta.AddDate(0, 0, -2)
		if candidato.Before(hoy) {
			candidato = hoy
		}
		return candidato, hasta
	}

	// ambos presentes
	desde, err1 := time.Parse("2006-01-02", desdeStr)
	hasta, err2 := time.Parse("2006-01-02", hastaStr)
	if err1 != nil {
		desde = hoy
	}
	if err2 != nil {
		hasta = hoy
	}
	return desde, hasta
}

// ReservaSimple es la representación plana de una reserva para GET /bd/reservas.
type ReservaSimple struct {
	ID        int    `json:"id" example:"44"`
	Local     string `json:"local" example:"SAN MARTIN"`
	Tipo      string `json:"tipo" example:"M"`
	Fecha     string `json:"fecha" example:"2026-05-23"`
	HoraDesde string `json:"hora_desde" example:"09:00"`
	HoraHasta string `json:"hora_hasta" example:"10:00"`
	Cliente   string `json:"cliente" example:"Maria Lopez"`
	// ClienteID es el cliente registrado dueño de la reserva; ausente si esta por vincular.
	ClienteID          *int     `json:"cliente_id,omitempty" example:"12"`
	Estado             *string  `json:"estado,omitempty" example:"AGENDADO"`
	NumeroTelefono     *string  `json:"numero_telefono,omitempty" example:"+59170011223"`
	TelefonoE164       *string  `json:"telefono_e164,omitempty" example:"+59170011223"`
	PlanID             *int     `json:"plan_id,omitempty" example:"21"`
	Servicio           *string  `json:"servicio,omitempty" example:"Depilacion Laser"`
	ServicioSolicitado *string  `json:"servicio_solicitado,omitempty" example:"Piernas completas"`
	ServicioConfirmado *string  `json:"servicio_confirmado,omitempty" example:"Depilacion Laser Piernas"`
	Precio             *float64 `json:"precio,omitempty" example:"350"`
	// Modalidad del servicio guardada en la reserva; ausente en historicos desconocidos.
	CostoVariable *bool   `json:"costo_variable,omitempty" example:"true"`
	Notas         *string `json:"notas,omitempty" example:"Primera sesion del plan"`
	Notificado    bool    `json:"notificado" example:"false"`
	// AlertaInventario avisa que faltaba stock de insumos al agendar (solo informativo).
	AlertaInventario bool   `json:"alerta_inventario" example:"false"`
	CreadoEn         string `json:"creado_en" example:"2026-05-23T15:04:05Z"`
	ActualizadoEn    string `json:"actualizado_en" example:"2026-05-23T16:04:05Z"`
}

type ResumenReservasSemana struct {
	TotalReservas int
	Lunes         int
	Martes        int
	Miercoles     int
	Jueves        int
	Viernes       int
	Sabado        int
}

type ResumenIngresosSemana struct {
	TotalIngresos float64
	Lunes         float64
	Martes        float64
	Miercoles     float64
	Jueves        float64
	Viernes       float64
	Sabado        float64
}

type ResumenReservas struct {
	// ReservasDia son las reservas del dia que se atienden: AGENDADO (por atender) + COMPLETADO (ya atendidas).
	ReservasDia             int
	ReservasAgendadasDia    int
	ServiciosCompletadosDia int
	// ReservasCanceladasDia son las reservas con fecha del dia en estado CANCELADO.
	ReservasCanceladasDia int
	IngresosDia           float64
	IngresosSemana        float64
	// CobrosDia es la cantidad de pagos PAGADOS del dia (antes se exponia como cancelaciones_hoy).
	CobrosDia int
	Semana    ResumenReservasSemana
	Ingresos  ResumenIngresosSemana
}

type FiltroReservasSimple struct {
	Context    context.Context
	Local      string
	Fecha      string
	FechaDesde string
	FechaHasta string
	Cliente    string
	// ClienteID filtra las reservas de un cliente registrado.
	ClienteID          *int
	NumeroTelefono     string
	ServicioSolicitado string
	ServicioConfirmado string
	Busqueda           string
	Estado             string
	ExcluirEstado      string
	Tipo               string
	VigenteFecha       string
	VigenteHora        string
	VigenciaPendientes bool
	Orden              string
	PageLimit          int
	CursorSet          bool
	CursorLocal        string
	CursorFecha        time.Time
	CursorHora         string
	CursorID           int
	OrdenarPor         string
	OrdenDesc          bool
	Offset             int
}

func (s *ReservasPGService) GetReservasAgendadasNoNotificadas(limit int, localNombre string) ([]ReservaNotificacion, error) {
	return s.GetReservasAgendadasNoNotificadasContext(context.Background(), limit, localNombre)
}

func (s *ReservasPGService) GetReservasAgendadasNoNotificadasContext(ctx context.Context, limit int, localNombre string) ([]ReservaNotificacion, error) {
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}

	reservas, err := s.repo.GetReservasAgendadasNoNotificadas(ctx, strings.TrimSpace(localNombre), limit)
	if err != nil {
		return nil, err
	}
	resultado := make([]ReservaNotificacion, 0, len(reservas))
	for _, rv := range reservas {
		resultado = append(resultado, reservaNotificacionDesdePG(rv))
	}
	return resultado, nil
}

// ReservaNotificacion es la respuesta mínima de la campanita. No reutiliza
// ReservaSimple para no serializar campos ajenos a una notificación.
type ReservaNotificacion struct {
	ID                 int     `json:"id" example:"44"`
	Local              string  `json:"local" example:"SAN MARTIN"`
	Fecha              string  `json:"fecha" example:"2026-05-23"`
	HoraDesde          string  `json:"hora_desde" example:"09:00"`
	HoraHasta          string  `json:"hora_hasta" example:"10:00"`
	Cliente            string  `json:"cliente" example:"Maria Lopez"`
	NumeroTelefono     *string `json:"numero_telefono,omitempty" example:"70011223"`
	Servicio           *string `json:"servicio,omitempty" example:"Depilacion Laser"`
	ServicioSolicitado *string `json:"servicio_solicitado,omitempty" example:"Piernas completas"`
	ServicioConfirmado *string `json:"servicio_confirmado,omitempty" example:"Depilacion Laser Piernas"`
	CreadoEn           string  `json:"creado_en" example:"2026-05-23T15:04:05Z"`
}

func reservaNotificacionDesdePG(rv models.ReservaNotificacionPG) ReservaNotificacion {
	return ReservaNotificacion{
		ID:                 rv.ID,
		Local:              rv.LocalNombre,
		Fecha:              rv.Fecha.Format("2006-01-02"),
		HoraDesde:          formatHoraService(rv.HoraDesde),
		HoraHasta:          formatHoraService(rv.HoraHasta),
		Cliente:            rv.Cliente,
		NumeroTelefono:     rv.NumeroTelefono,
		Servicio:           rv.ServicioNombre,
		ServicioSolicitado: rv.ServicioSolicitado,
		ServicioConfirmado: rv.ServicioConfirmado,
		CreadoEn:           rv.CreadoEn.Format(time.RFC3339),
	}
}

func (s *ReservasPGService) GetReservasSimple(f FiltroReservasSimple) ([]ReservaSimple, error) {
	if f.OrdenarPor != "" {
		if _, ok := pgsqlrepo.ReservasOrdenables[f.OrdenarPor]; !ok {
			return nil, errors.New("ordenar_por invalido")
		}
	}
	if f.Offset < 0 {
		return nil, errors.New("offset invalido")
	}
	filtro := repository.FiltroReservasPG{
		Context:            f.Context,
		LocalNombre:        f.Local,
		Cliente:            f.Cliente,
		ClienteID:          f.ClienteID,
		NumeroTelefono:     f.NumeroTelefono,
		ServicioSolicitado: f.ServicioSolicitado,
		ServicioConfirmado: f.ServicioConfirmado,
		Busqueda:           f.Busqueda,
		Estado:             f.Estado,
		ExcluirEstado:      f.ExcluirEstado,
		SoloActivas:        true,
		PageLimit:          f.PageLimit, CursorSet: f.CursorSet, CursorLocal: f.CursorLocal,
		CursorFecha: f.CursorFecha, CursorHora: f.CursorHora, CursorID: f.CursorID,
		VigenciaPendientes: f.VigenciaPendientes, OrdenCronologico: f.Orden == "cronologico",
		OrdenarPor: f.OrdenarPor, OrdenDesc: f.OrdenDesc, Offset: f.Offset,
	}
	if f.Tipo != "" {
		filtro.TipoEspacio = tipoNombreALetra(f.Tipo)
	}
	if f.Fecha != "" {
		t, err := time.Parse("2006-01-02", f.Fecha)
		if err != nil {
			return nil, fmt.Errorf("formato de fecha inválido, use YYYY-MM-DD")
		}
		filtro.Fecha = &t
	}
	if f.FechaDesde != "" {
		t, err := time.Parse("2006-01-02", f.FechaDesde)
		if err != nil {
			return nil, fmt.Errorf("formato de fecha_desde inválido, use YYYY-MM-DD")
		}
		filtro.FechaDesde = &t
	}
	if f.FechaHasta != "" {
		t, err := time.Parse("2006-01-02", f.FechaHasta)
		if err != nil {
			return nil, fmt.Errorf("formato de fecha_hasta inválido, use YYYY-MM-DD")
		}
		filtro.FechaHasta = &t
	}
	if f.VigenteFecha != "" {
		t, err := time.Parse("2006-01-02", f.VigenteFecha)
		if err != nil {
			return nil, fmt.Errorf("formato de vigente_fecha invalido, use YYYY-MM-DD")
		}
		filtro.VigenteFecha = &t
	}
	if f.VigenteHora != "" {
		if _, err := time.Parse("15:04", f.VigenteHora); err != nil {
			return nil, fmt.Errorf("formato de vigente_hora invalido, use HH:MM")
		}
		filtro.VigenteHora = f.VigenteHora
	}
	reservas, err := s.repo.GetReservas(filtro)
	if err != nil {
		return nil, err
	}
	resultado := make([]ReservaSimple, 0, len(reservas))
	for _, rv := range reservas {
		resultado = append(resultado, reservaSimpleDesdePG(rv))
	}
	return resultado, nil
}

func (s *ReservasPGService) CountReservasSimple(f FiltroReservasSimple) (int, error) {
	filtro := repository.FiltroReservasPG{
		Context: f.Context, LocalNombre: f.Local, Cliente: f.Cliente, ClienteID: f.ClienteID,
		NumeroTelefono: f.NumeroTelefono, ServicioSolicitado: f.ServicioSolicitado,
		ServicioConfirmado: f.ServicioConfirmado, Busqueda: f.Busqueda,
		Estado: f.Estado, ExcluirEstado: f.ExcluirEstado, SoloActivas: true,
		VigenciaPendientes: f.VigenciaPendientes, OrdenCronologico: f.Orden == "cronologico",
	}
	if f.Tipo != "" {
		filtro.TipoEspacio = tipoNombreALetra(f.Tipo)
	}
	parseDate := func(raw, name string) (*time.Time, error) {
		if raw == "" {
			return nil, nil
		}
		value, err := time.Parse("2006-01-02", raw)
		if err != nil {
			return nil, fmt.Errorf("formato de %s invalido, use YYYY-MM-DD", name)
		}
		return &value, nil
	}
	var err error
	if filtro.Fecha, err = parseDate(f.Fecha, "fecha"); err != nil {
		return 0, err
	}
	if filtro.FechaDesde, err = parseDate(f.FechaDesde, "fecha_desde"); err != nil {
		return 0, err
	}
	if filtro.FechaHasta, err = parseDate(f.FechaHasta, "fecha_hasta"); err != nil {
		return 0, err
	}
	if filtro.VigenteFecha, err = parseDate(f.VigenteFecha, "vigente_fecha"); err != nil {
		return 0, err
	}
	if f.VigenteHora != "" {
		if _, err = time.Parse("15:04", f.VigenteHora); err != nil {
			return 0, fmt.Errorf("formato de vigente_hora invalido, use HH:MM")
		}
		filtro.VigenteHora = f.VigenteHora
	}
	return s.repo.CountReservas(filtro)
}

func reservaSimpleDesdePG(rv models.ReservaPGCompleta) ReservaSimple {
	return ReservaSimple{
		ID:                 rv.ID,
		Local:              rv.LocalNombre,
		Tipo:               tipoLetraANombreService(rv.TipoEspacio),
		Fecha:              rv.Fecha.Format("2006-01-02"),
		HoraDesde:          formatHoraService(rv.HoraDesde),
		HoraHasta:          formatHoraService(rv.HoraHasta),
		Cliente:            rv.Cliente,
		ClienteID:          rv.ClienteID,
		Estado:             rv.Estado,
		NumeroTelefono:     rv.NumeroTelefono,
		TelefonoE164:       rv.TelefonoE164,
		PlanID:             rv.PlanID,
		Servicio:           rv.ServicioNombre,
		ServicioSolicitado: rv.ServicioSolicitado,
		ServicioConfirmado: rv.ServicioConfirmado,
		Precio:             rv.Precio,
		CostoVariable:      rv.CostoVariable,
		Notas:              rv.Notas,
		Notificado:         rv.Notificado,
		AlertaInventario:   rv.AlertaInventario,
		CreadoEn:           rv.CreadoEn.Format(time.RFC3339),
		ActualizadoEn:      rv.ActualizadoEn.Format(time.RFC3339),
	}
}

func (s *ReservasPGService) GetResumenReservasContext(ctx context.Context, fecha time.Time, localNombre string, localID *int) (*ResumenReservas, error) {
	return s.getResumenReservas(ctx, fecha, localNombre, localID)
}

func (s *ReservasPGService) GetReservaByID(id int, localID *int) (*ReservaSimple, error) {
	rv, err := s.repo.GetReservaByID(id)
	if err != nil {
		return nil, err
	}
	if localID != nil && (rv.LocalID == nil || *rv.LocalID != *localID) {
		return nil, errors.New("reserva no encontrada")
	}

	return &ReservaSimple{
		ID:                 rv.ID,
		ClienteID:          rv.ClienteID,
		Local:              rv.LocalNombre,
		Tipo:               tipoLetraANombreService(rv.TipoEspacio),
		Fecha:              rv.Fecha.Format("2006-01-02"),
		HoraDesde:          formatHoraService(rv.HoraDesde),
		HoraHasta:          formatHoraService(rv.HoraHasta),
		Cliente:            rv.Cliente,
		Estado:             rv.Estado,
		NumeroTelefono:     rv.NumeroTelefono,
		TelefonoE164:       rv.TelefonoE164,
		PlanID:             rv.PlanID,
		Servicio:           rv.ServicioNombre,
		ServicioSolicitado: rv.ServicioSolicitado,
		ServicioConfirmado: rv.ServicioConfirmado,
		Precio:             rv.Precio,
		CostoVariable:      rv.CostoVariable,
		Notas:              rv.Notas,
		Notificado:         rv.Notificado,
		AlertaInventario:   rv.AlertaInventario,
		CreadoEn:           rv.CreadoEn.Format(time.RFC3339),
		ActualizadoEn:      rv.ActualizadoEn.Format(time.RFC3339),
	}, nil
}

func (s *ReservasPGService) DeleteReserva(id int) error {
	return s.EliminarReserva(id, repository.ConsumoActor{})
}

// EliminarReserva anula la reserva y, si ya habia descontado insumos, devuelve el stock
// en la misma transaccion (RN-16).
func (s *ReservasPGService) EliminarReserva(id int, actor repository.ConsumoActor) error {
	// Eliminar una reserva completada devuelve su sesion al paquete (y, si hay inventario, el stock).
	hook := func(tx *sqlx.Tx) error { return pgsqlrepo.LiberarSesionPorReservaTx(tx, id) }
	if s.consumo != nil {
		hook = combinarHooksTx(s.consumo.HookEliminar(id, actor), hook)
	}
	if err := s.repo.AnularReservaConHook(id, hook); err != nil {
		return err
	}
	if s.consumo != nil {
		// Si devolvio stock, otras reservas del local pueden dejar de estar en falta.
		s.consumo.refrescarLocalDe(id)
	}
	return nil
}

// combinarHooksTx encadena acciones transaccionales en orden; ignora las nil.
func combinarHooksTx(hooks ...func(*sqlx.Tx) error) func(*sqlx.Tx) error {
	return func(tx *sqlx.Tx) error {
		for _, h := range hooks {
			if h == nil {
				continue
			}
			if err := h(tx); err != nil {
				return err
			}
		}
		return nil
	}
}

func (s *ReservasPGService) ActualizarNotificacionReserva(id int, notificado bool) error {
	if id <= 0 {
		return errors.New("id no valido")
	}

	err := s.repo.UpdateReservaNotificado(id, notificado)
	if err != nil {
		if esReservaNoEncontrada(err) {
			return errors.New("No se pudo encontrar la reserva")
		}
		return err
	}

	return nil
}

func (s *ReservasPGService) ActualizarNotificacionReservas(ids []int, notificado bool) (int, error) {
	if len(ids) == 0 {
		return 0, errors.New("ids es requerido")
	}

	vistos := map[int]bool{}
	idsValidos := make([]int, 0, len(ids))
	for _, id := range ids {
		if id <= 0 {
			return 0, errors.New("ids contiene un valor invalido")
		}
		if vistos[id] {
			continue
		}
		vistos[id] = true
		idsValidos = append(idsValidos, id)
	}

	actualizadas, err := s.repo.UpdateReservasNotificado(idsValidos, notificado)
	if err != nil {
		return 0, err
	}

	return actualizadas, nil
}

func (s *ReservasPGService) GetResumenReservas(fecha time.Time, localNombre string, localID *int) (*ResumenReservas, error) {
	return s.getResumenReservas(context.Background(), fecha, localNombre, localID)
}

func (s *ReservasPGService) getResumenReservas(ctx context.Context, fecha time.Time, localNombre string, localID *int) (*ResumenReservas, error) {
	fechaDia := fecha.Truncate(24 * time.Hour)
	esDomingo := fechaDia.Weekday() == time.Sunday
	fechaSemanaHasta := fechaDia
	if esDomingo {
		fechaSemanaHasta = fechaSemanaHasta.AddDate(0, 0, -1)
	}
	localNombre = strings.TrimSpace(localNombre)
	if localID != nil {
		localNombre = ""
	} else if localNombre != "" {
		resolvedLocalID, err := s.repo.GetLocalIDByNombre(localNombre)
		if err != nil {
			return nil, err
		}
		localID = &resolvedLocalID
		localNombre = ""
	}

	var reservasDia []models.ReservaPGCompleta
	if !esDomingo {
		var err error
		reservasDia, err = s.repo.GetReservas(repository.FiltroReservasPG{
			Context:     ctx,
			LocalID:     localID,
			LocalNombre: localNombre,
			Fecha:       &fechaDia,
			SoloActivas: true,
		})
		if err != nil {
			return nil, err
		}
	}

	lunes := inicioSemana(fechaSemanaHasta)
	// Las reservas cuentan la semana completa (lunes a sabado), tambien los dias que aun no llegaron:
	// ya hay citas agendadas a futuro. Los ingresos si terminan en la fecha consultada.
	sabado := lunes.AddDate(0, 0, 5)
	reservasSemana, err := s.repo.GetReservas(repository.FiltroReservasPG{
		Context:     ctx,
		LocalID:     localID,
		LocalNombre: localNombre,
		FechaDesde:  &lunes,
		FechaHasta:  &sabado,
		SoloActivas: true,
	})
	if err != nil {
		return nil, err
	}

	resumenPagos, err := s.repo.GetResumenPagosReservas(repository.FiltroResumenPagosReservas{
		Context:     ctx,
		LocalID:     localID,
		LocalNombre: localNombre,
		Fecha:       fechaSemanaHasta,
		FechaDesde:  lunes,
		FechaHasta:  fechaSemanaHasta,
	})
	if err != nil {
		return nil, err
	}

	resumen := &ResumenReservas{}
	if !esDomingo {
		resumen.IngresosDia = resumenPagos.IngresosDia
		resumen.CobrosDia = resumenPagos.CobrosDia
	}
	resumen.IngresosSemana = resumenPagos.IngresosSemana
	resumen.Ingresos = ResumenIngresosSemana{
		TotalIngresos: resumenPagos.IngresosSemana,
		Lunes:         resumenPagos.IngresosLunes,
		Martes:        resumenPagos.IngresosMartes,
		Miercoles:     resumenPagos.IngresosMiercoles,
		Jueves:        resumenPagos.IngresosJueves,
		Viernes:       resumenPagos.IngresosViernes,
		Sabado:        resumenPagos.IngresosSabado,
	}

	for _, rv := range reservasDia {
		estado := strings.TrimSpace(stringValue(rv.Estado))
		switch {
		case strings.EqualFold(estado, "AGENDADO"):
			resumen.ReservasAgendadasDia++
		case strings.EqualFold(estado, "COMPLETADO"):
			resumen.ServiciosCompletadosDia++
		case strings.EqualFold(estado, "CANCELADO"):
			resumen.ReservasCanceladasDia++
		}
	}
	resumen.ReservasDia = resumen.ReservasAgendadasDia + resumen.ServiciosCompletadosDia

	// Una reserva atendida sigue contando en su dia: al pasar de AGENDADO a COMPLETADO no desaparece de la semana.
	for _, rv := range reservasSemana {
		estado := strings.TrimSpace(stringValue(rv.Estado))
		if !strings.EqualFold(estado, "AGENDADO") && !strings.EqualFold(estado, "COMPLETADO") {
			continue
		}

		resumen.Semana.TotalReservas++
		switch rv.Fecha.Weekday() {
		case time.Monday:
			resumen.Semana.Lunes++
		case time.Tuesday:
			resumen.Semana.Martes++
		case time.Wednesday:
			resumen.Semana.Miercoles++
		case time.Thursday:
			resumen.Semana.Jueves++
		case time.Friday:
			resumen.Semana.Viernes++
		case time.Saturday:
			resumen.Semana.Sabado++
		}
	}

	return resumen, nil
}

func tipoLetraANombreService(letra string) string {
	switch strings.ToUpper(letra) {
	case "M":
		return "mesa"
	case "B":
		return "bicicleta"
	}
	return strings.ToLower(letra)
}

func formatHoraService(h string) string {
	if len(h) > 5 {
		h = h[:5]
	}
	return h
}

// POST
type CrearReservaPGInput struct {
	Local     string
	Fecha     string
	HoraDesde string
	HoraHasta string
	Tipo      string
	Cliente   string
	// ClienteID lo elige el panel interno (opcional: sin el la reserva queda por vincular). El formulario publico no lo manda: se vincula solo por telefono exacto y unico.
	ClienteID          *int
	Telefono           string
	TelefonoE164       *string
	Estado             string
	ServicioID         *int
	Servicio           string
	ServicioSolicitado string
	ServicioConfirmado *string
	Precio             *float64
	Notas              string
	PlanID             *int
	// Autenticado indica que la peticion trae un token valido (panel interno). Solo esos
	// usuarios ven advertencias de inventario y quedan sujetos a la politica BLOQUEAR.
	Autenticado bool
	// ConfirmarDuplicado indica que el usuario ya vio el aviso de que el cliente tiene otra
	// reserva ese dia y quiere crearla igual.
	ConfirmarDuplicado bool
	// Actor se usa para el kardex si el alta descuenta insumos.
	Actor repository.ConsumoActor
}

// ReservaDuplicadaItem resume una reserva que el cliente ya tiene en el dia.
type ReservaDuplicadaItem struct {
	ID        int
	Local     string
	HoraDesde string
	HoraHasta string
	Servicio  string
	Estado    string
}

// ReservaDuplicadaError avisa que el cliente ya tiene reservas ese dia. El panel interno
// debe pedir confirmacion y reenviar con ConfirmarDuplicado.
type ReservaDuplicadaError struct {
	Reservas []ReservaDuplicadaItem
}

func (e *ReservaDuplicadaError) Error() string {
	return "el cliente ya tiene una reserva ese dia"
}

// CrearReservaResultado es el resultado de crear una reserva.
type CrearReservaResultado struct {
	ID                     int
	AlertaInventario       bool
	AdvertenciasInventario []models.AdvertenciaInventario
}

func (s *ReservasPGService) CrearReserva(input CrearReservaPGInput) (int, error) {
	res, err := s.CrearReservaConAvisos(input)
	return res.ID, err
}

// CrearReservaConAvisos crea la reserva y devuelve ademas las advertencias de inventario.
func (s *ReservasPGService) CrearReservaConAvisos(input CrearReservaPGInput) (CrearReservaResultado, error) {
	id, _, err := s.crearReservaBase(input)
	if err != nil {
		return CrearReservaResultado{ID: id}, err
	}
	res := CrearReservaResultado{ID: id}
	if s.consumo != nil {
		warns, err := s.consumo.DespuesDeCrear(id)
		if err != nil {
			// La reserva ya esta guardada: un fallo del inventario no debe perderla.
			log.Printf("[inventario] no se pudo evaluar la disponibilidad de la reserva %d: %v", id, err)
			return res, nil
		}
		res.AlertaInventario = len(warns) > 0
		if input.Autenticado {
			res.AdvertenciasInventario = warns
		}
	}
	return res, nil
}

func (s *ReservasPGService) crearReservaBase(input CrearReservaPGInput) (int, string, error) {
	telefonoE164, err := telefono.ResolveE164(input.Telefono, input.TelefonoE164)
	if err != nil {
		return 0, "", err
	}
	fecha, err := time.Parse("2006-01-02", input.Fecha)
	if err != nil {
		return 0, "", fmt.Errorf("formato de fecha inválido, use YYYY-MM-DD")
	}

	if input.PlanID != nil {
		if err := s.validarPaqueteUsable(*input.PlanID); err != nil {
			return 0, "", err
		}
	}

	horaHasta := input.HoraHasta
	if horaHasta == "" {
		horaHasta = sumar60Min(input.HoraDesde)
	}
	if err := validarHorarioAtencion(input.Local, fecha, input.HoraDesde, horaHasta); err != nil {
		return 0, "", err
	}

	/* COMENTADO HASTA QUE FRONTEND RECUPERE SERVICIOS DE LA BD

	// 1. Validar servicio
	if strings.TrimSpace(input.Servicio) != "" {

		servicio, err := s.serviciosRepo.GetServicioByNombre(input.Servicio)
		if err != nil {
			return 0, "", err
		}

		if strings.TrimSpace(servicio.TipoEspacio) != "" {
			input.Tipo = strings.ToUpper(servicio.TipoEspacio)

		} else if strings.TrimSpace(input.Tipo) != "" {
			input.Tipo = strings.ToUpper(input.Tipo)
		}

		if input.Precio == nil {

			var precio float64

			_, err := fmt.Sscanf(servicio.Costo, "%f", &precio)
			if err != nil {
				return 0, "", fmt.Errorf(
					"Error al convertir precio del servicio '%s'",
					servicio.Nombre,
				)
			}

			input.Precio = &precio
		}
	}
	*/

	// Mantener comportamiento manual temporal
	input.Tipo = strings.ToUpper(strings.TrimSpace(input.Tipo))
	input.Servicio = strings.TrimSpace(input.Servicio)
	input.ServicioSolicitado = strings.TrimSpace(input.ServicioSolicitado)
	if input.ServicioSolicitado == "" {
		input.ServicioSolicitado = input.Servicio
	}
	if input.ServicioConfirmado != nil {
		servicio := strings.TrimSpace(*input.ServicioConfirmado)
		input.ServicioConfirmado = &servicio
	}

	servicioReserva, servicioEncontrado := s.servicioParaReserva(input)
	var costoVariable *bool
	if servicioEncontrado {
		variable := servicioReserva.CostoVariable
		costoVariable = &variable
	}
	requiereEvaluacion := true
	servicioDirectoManual := ""
	if servicioEncontrado {
		requiereEvaluacion = servicioReserva.RequiereEvaluacion
		if input.Servicio == "" {
			input.Servicio = strings.TrimSpace(servicioReserva.Nombre)
		}
		if input.ServicioSolicitado == "" {
			input.ServicioSolicitado = strings.TrimSpace(servicioReserva.Nombre)
		}
		if strings.TrimSpace(servicioReserva.TipoEspacio) != "" {
			input.Tipo = strings.ToUpper(strings.TrimSpace(servicioReserva.TipoEspacio))
		}
	} else if servicioDirecto, ok := servicioNoRequiereEvaluacionManual(input); ok {
		requiereEvaluacion = false
		servicioDirectoManual = servicioDirecto
	}

	estadoFinal := "PENDIENTE"
	if !requiereEvaluacion {
		estadoFinal = "AGENDADO"
	}
	if strings.TrimSpace(input.Estado) != "" {
		estadoRecibido, err := NormalizarEstadoReserva(input.Estado)
		if err != nil {
			return 0, "", err
		}
		if estadoRecibido == "RECHAZADO" || estadoRecibido == "COMPLETADO" {
			return 0, "", errors.New("estado inicial inválido para una reserva nueva")
		}
		estadoFinal = estadoRecibido
	}
	// Solo autorellenar el servicio confirmado cuando la reserva queda agendada;
	// una reserva PENDIENTE no debe tener servicio confirmado hasta su aprobación.
	if estadoFinal == "AGENDADO" && (input.ServicioConfirmado == nil || strings.TrimSpace(*input.ServicioConfirmado) == "") {
		servicio := strings.TrimSpace(servicioDirectoManual)
		if servicioReserva != nil {
			servicio = strings.TrimSpace(servicioReserva.Nombre)
		}
		input.ServicioConfirmado = &servicio
	}

	/*if err := s.validarDisponibilidad(input.Local, &fecha, input.HoraDesde, horaHasta, input.Tipo, nil); err != nil {
		return 0, "", err
	}*/

	// Aviso de reserva repetida (solo panel interno): el formulario publico no consulta
	// reservas ajenas, para no exponer datos de otros clientes.
	if input.Autenticado && !input.ConfirmarDuplicado {
		if err := s.avisarReservaDuplicada(input.Telefono, fecha, 0); err != nil {
			return 0, "", err
		}
	}

	// Politica BLOQUEAR (solo panel interno): se evalua antes de guardar. Con ADVERTIR (default)
	// la reserva se guarda igual y el aviso se calcula despues de crearla (RN-12/RN-13).
	if s.consumo != nil && input.Autenticado {
		if localID, errLocal := s.repo.GetLocalIDByNombre(input.Local); errLocal == nil {
			nombres := []string{stringValue(input.ServicioConfirmado), input.Servicio, input.ServicioSolicitado}
			if err := s.consumo.ValidarPoliticaAlCrear(true, localID, nombres); err != nil {
				return 0, "", err
			}
		}
	}

	clienteID, err := s.clienteDeLaReserva(input, telefonoE164)
	if err != nil {
		return 0, "", err
	}

	id, err := s.repo.CreateReserva(repository.CreateReservaInput{
		LocalNombre:        input.Local,
		TipoEspacio:        strings.ToUpper(input.Tipo),
		Fecha:              fecha,
		HoraDesde:          input.HoraDesde,
		HoraHasta:          horaHasta,
		Cliente:            input.Cliente,
		ClienteID:          clienteID,
		Estado:             estadoFinal,
		NumeroTelefono:     input.Telefono,
		TelefonoE164:       telefonoE164,
		ServicioNombre:     input.Servicio,
		ServicioSolicitado: input.ServicioSolicitado,
		ServicioConfirmado: input.ServicioConfirmado,
		Precio:             input.Precio,
		CostoVariable:      costoVariable,
		Notas:              input.Notas,
		PlanID:             input.PlanID,
	})
	return id, estadoFinal, err
}

// avisarReservaDuplicada devuelve ReservaDuplicadaError si el telefono ya tiene reservas
// vigentes (no rechazadas) en la fecha, en cualquier local. excluirID omite la reserva que
// se esta moviendo para que no se avise contra si misma.
func (s *ReservasPGService) avisarReservaDuplicada(telefono string, fecha time.Time, excluirID int) error {
	// Sin telefono el filtro no restringe nada y traeria reservas de todos los clientes.
	if strings.TrimSpace(telefono) == "" {
		return nil
	}
	existentes, err := s.repo.GetReservas(repository.FiltroReservasPG{
		Fecha:          &fecha,
		NumeroTelefono: telefono,
		SoloActivas:    true,
	})
	if err != nil {
		return err
	}
	var items []ReservaDuplicadaItem
	for _, rv := range existentes {
		estado := strings.ToUpper(strings.TrimSpace(stringValue(rv.Estado)))
		if estado == "RECHAZADO" || rv.ID == excluirID {
			continue
		}
		items = append(items, ReservaDuplicadaItem{
			ID:        rv.ID,
			Local:     rv.LocalNombre,
			HoraDesde: formatHoraService(rv.HoraDesde),
			HoraHasta: formatHoraService(rv.HoraHasta),
			Servicio:  strings.TrimSpace(stringValue(rv.ServicioNombre)),
			Estado:    estado,
		})
	}
	if len(items) == 0 {
		return nil
	}
	return &ReservaDuplicadaError{Reservas: items}
}

func (s *ReservasPGService) servicioParaReserva(input CrearReservaPGInput) (*models.ServicioItem, bool) {
	if s.serviciosRepo == nil {
		return nil, false
	}

	if input.ServicioID != nil && *input.ServicioID > 0 {
		servicio, err := s.serviciosRepo.GetServicioByID(*input.ServicioID)
		if err == nil && servicio != nil {
			return servicio, true
		}
	}

	candidatos := []string{}
	if input.ServicioConfirmado != nil {
		candidatos = append(candidatos, *input.ServicioConfirmado)
	}
	candidatos = append(candidatos, input.ServicioSolicitado, input.Servicio)

	for _, nombre := range candidatos {
		nombre = strings.TrimSpace(nombre)
		if nombre == "" {
			continue
		}

		servicio, err := s.serviciosRepo.GetServicioByNombre(nombre)
		if err == nil && servicio != nil {
			return servicio, true
		}
	}

	return nil, false
}

func servicioNoRequiereEvaluacionManual(input CrearReservaPGInput) (string, bool) {
	candidatos := []string{}
	if input.ServicioConfirmado != nil {
		candidatos = append(candidatos, *input.ServicioConfirmado)
	}
	candidatos = append(candidatos, input.ServicioSolicitado, input.Servicio)

	for _, nombre := range candidatos {
		nombre = strings.TrimSpace(nombre)
		switch normalizarNombreServicio(nombre) {
		case "evaluacion", "limpieza facial", "limpieza facial premium":
			return nombre, true
		}
	}

	return "", false
}

func normalizarNombreServicio(nombre string) string {
	nombre = strings.ToLower(strings.TrimSpace(nombre))
	replacer := strings.NewReplacer(
		"á", "a",
		"é", "e",
		"í", "i",
		"ó", "o",
		"ú", "u",
		"Á", "a",
		"É", "e",
		"Í", "i",
		"Ó", "o",
		"Ú", "u",
	)
	return replacer.Replace(nombre)
}

type ActualizarEstadoReservaInput struct {
	Id                       int
	Estado                   string
	Causa                    string
	MotivoCancelacionTipo    string
	MotivoCancelacionDetalle string
	ServicioConfirmado       *string
	Precio                   *float64
	Tipo                     string
	// Actor se registra en el kardex cuando el cambio de estado descuenta insumos.
	Actor repository.ConsumoActor
}

// ActualizarEstadoReservaResultado informa el estado de inventario tras el cambio.
type ActualizarEstadoReservaResultado struct {
	AlertaInventario       bool
	AdvertenciasInventario []models.AdvertenciaInventario
}

func (s *ReservasPGService) ActualizarEstadoReserva(input ActualizarEstadoReservaInput) error {
	_, err := s.ActualizarEstadoReservaConAvisos(input)
	return err
}

// ActualizarEstadoReservaConAvisos cambia el estado. Al llegar al estado configurado para
// descontar (por defecto COMPLETADO) descuenta los insumos en la misma transaccion (RN-14); si no
// alcanza y la configuracion no permite stock negativo, el cambio no se aplica (409).
func (s *ReservasPGService) ActualizarEstadoReservaConAvisos(input ActualizarEstadoReservaInput) (ActualizarEstadoReservaResultado, error) {
	if strings.EqualFold(strings.TrimSpace(input.Estado), "COMPLETADO") {
		return ActualizarEstadoReservaResultado{}, errors.New("una reserva solo se completa al registrar una atencion")
	}
	err := s.actualizarEstadoReservaBase(input)
	var res ActualizarEstadoReservaResultado
	if err != nil || s.consumo == nil {
		return res, err
	}
	warns, errCalc := s.consumo.Recalcular(input.Id)
	if errCalc != nil {
		log.Printf("[inventario] no se pudo recalcular la alerta de la reserva %d: %v", input.Id, errCalc)
		return res, nil
	}
	res.AlertaInventario = len(warns) > 0
	res.AdvertenciasInventario = warns
	return res, nil
}

func (s *ReservasPGService) actualizarEstadoReservaBase(input ActualizarEstadoReservaInput) error {
	current, err := s.repo.GetReservaByID(input.Id)
	if err != nil {
		if esReservaNoEncontrada(err) {
			return errors.New("No se pudo encontrar la reserva")
		}
		return errors.New("No se pudo recuperar la reserva")
	}

	estadoActual, err := estadoReservaActual(current)
	if err != nil {
		return err
	}

	estado, err := NormalizarEstadoReserva(input.Estado)
	if err != nil {
		return err
	}
	// Una cancelación es terminal y conserva su motivo/auditoría originales. A diferencia
	// de otros cambios idempotentes, no se debe volver a aplicar porque puede reejecutar
	// la reversión de consumos o de una sesión de paquete.
	if estadoActual == "CANCELADO" {
		return errors.New("una reserva cancelada no puede cambiar de estado")
	}

	if !canTransitionReservaEstado(estadoActual, estado) {
		return fmt.Errorf("transicion de estado invalida: %s -> %s", estadoActual, estado)
	}

	if estado == "RECHAZADO" && strings.TrimSpace(input.Causa) == "" {
		return errors.New("causa es requerida cuando el estado es RECHAZADO")
	}
	var motivoCancelacionTipo, motivoCancelacionDetalle *string
	if estado == "CANCELADO" {
		tipo, err := normalizarMotivoCancelacion(input.MotivoCancelacionTipo)
		if err != nil {
			return err
		}
		detalle := strings.TrimSpace(input.MotivoCancelacionDetalle)
		if tipo == "OTRO" && detalle == "" {
			return errors.New("detalle es requerido cuando el motivo de cancelacion es OTRO")
		}
		motivoCancelacionTipo, motivoCancelacionDetalle = &tipo, limpiarTexto(&detalle)
	}

	var tipoEspacio *string
	if strings.TrimSpace(input.Tipo) != "" {
		tipo := strings.ToUpper(strings.TrimSpace(input.Tipo))
		if tipo != "M" && tipo != "B" {
			return errors.New("tipo inválido, valores permitidos: M, B")
		}
		tipoEspacio = &tipo
	}

	var servicioConfirmado *string
	if input.ServicioConfirmado != nil {
		servicio := strings.TrimSpace(*input.ServicioConfirmado)
		servicioConfirmado = &servicio
	}

	costoVariable, actualizarCosto := s.modalidadCostoParaCambio(current, servicioConfirmado, true)
	limpiarPrecio := actualizarCosto && costoVariable != nil && *costoVariable && input.Precio == nil

	var onApplied func(*sqlx.Tx) error
	if s.consumo != nil {
		if estado == "AGENDADO" && estadoActual != "AGENDADO" {
			if err := s.consumo.ValidarPoliticaAlAgendar(input.Id); err != nil {
				return err
			}
		}
	}
	// Una reserva imputada a un paquete consume su siguiente sesion al completarse (por defecto) o al agendarse,
	// segun el parametro. Completar siempre lo intenta: es idempotente y cubre lo agendado antes del cambio.
	if estado == "COMPLETADO" || (estado == "AGENDADO" && s.sesionPaqueteAlAgendar()) {
		onApplied = combinarHooksTx(onApplied, func(tx *sqlx.Tx) error {
			return pgsqlrepo.MarcarSesionPorReservaTx(tx, input.Id)
		})
	}
	// Cancelar una reserva devuelve la sesión de paquete y revierte solo salidas históricas
	// que hubieran quedado asociadas a la reserva. Las reservas nuevas no descuentan stock.
	if estado == "CANCELADO" {
		onApplied = combinarHooksTx(onApplied, func(tx *sqlx.Tx) error {
			if err := pgsqlrepo.LiberarSesionPorReservaTx(tx, input.Id); err != nil {
				return err
			}
			if s.consumo != nil {
				return s.consumo.HookEliminar(input.Id, input.Actor)(tx)
			}
			return nil
		})
	}
	return s.repo.UpdateReservaEstado(repository.UpdateReservaEstadoInput{
		OnApplied:                onApplied,
		ID:                       input.Id,
		Estado:                   estado,
		EstadoActualEsperado:     estadoActual,
		MotivoCancelacionTipo:    motivoCancelacionTipo,
		MotivoCancelacionDetalle: motivoCancelacionDetalle,
		CanceladoPorID:           input.Actor.UsuarioID,
		CanceladoPor:             limpiarTexto(&input.Actor.UsuarioNombre),
		ServicioConfirmado:       servicioConfirmado,
		Precio:                   input.Precio,
		PrecioSet:                limpiarPrecio,
		CostoVariable:            costoVariable,
		CostoVariableSet:         actualizarCosto,
		TipoEspacio:              tipoEspacio,
	})
}

// PATCH
type ActualizarReservaPGInput struct {
	Id    int
	Local string

	NuevaFecha              string
	NuevaHoraDesde          string
	NuevaHoraHasta          string
	NuevoTipo               string
	NuevoCliente            string
	NuevoNumeroTelefono     string
	NuevoTelefonoE164       *string
	NuevoServicio           string
	NuevoServicioSolicitado string
	NuevoServicioConfirmado string
	NuevoPrecio             *float64
	LimpiarPrecio           bool
	NuevasNotas             string
	NuevoLocal              string
	NuevoPlanID             *int
	// LimpiarPlanID desvincula la reserva de su plan (plan_id = NULL).
	LimpiarPlanID bool
	NuevoEstado   string
	// Actor se registra en la auditoría de la operación (por ejemplo, una cancelación).
	Actor repository.ConsumoActor
	// ConfirmarDuplicado indica que el usuario ya vio que el cliente tiene otra reserva en la
	// nueva fecha y quiere mover la reserva igual.
	ConfirmarDuplicado bool
}

func (s *ReservasPGService) ActualizarReserva(input ActualizarReservaPGInput) error {
	_, err := s.ActualizarReservaConAvisos(input)
	return err
}

// ActualizarReservaConAvisos edita la reserva y recalcula la alerta de inventario (RN-17): cambiar
// servicio, local o fecha puede cambiar la disponibilidad de insumos.
func (s *ReservasPGService) ActualizarReservaConAvisos(input ActualizarReservaPGInput) (ActualizarEstadoReservaResultado, error) {
	var res ActualizarEstadoReservaResultado
	if err := s.actualizarReservaBase(input); err != nil {
		return res, err
	}
	if s.consumo == nil {
		return res, nil
	}
	var warns []models.AdvertenciaInventario
	var err error
	warns, err = s.consumo.Recalcular(input.Id)
	if err != nil {
		log.Printf("[inventario] no se pudo recalcular la alerta de la reserva %d: %v", input.Id, err)
		return res, nil
	}
	res.AlertaInventario = len(warns) > 0
	res.AdvertenciasInventario = warns
	return res, nil
}

func (s *ReservasPGService) actualizarReservaBase(input ActualizarReservaPGInput) error {
	upd := repository.UpdateReservaInput{Id: input.Id}
	if input.LimpiarPrecio && input.NuevoPrecio != nil {
		return errors.New("limpiar_precio no puede combinarse con nuevo_precio")
	}
	upd.NuevoPrecioSet = input.LimpiarPrecio

	if input.NuevaFecha != "" {
		t, err := time.Parse("2006-01-02", input.NuevaFecha)
		if err != nil {
			return fmt.Errorf("formato de fecha inválido")
		}
		upd.NuevaFecha = &t
	}

	if input.NuevaHoraDesde != "" {
		upd.NuevaHoraDesde = &input.NuevaHoraDesde
		if input.NuevaHoraHasta == "" {
			hHasta := sumar60Min(input.NuevaHoraDesde)
			upd.NuevaHoraHasta = &hHasta
		}
	}
	if input.NuevaHoraHasta != "" {
		upd.NuevaHoraHasta = &input.NuevaHoraHasta
	}

	if input.NuevoServicio != "" {
		upd.NuevoServicio = &input.NuevoServicio
	}
	if input.NuevoServicioSolicitado != "" {
		upd.NuevoServicioSolicitado = &input.NuevoServicioSolicitado
	}
	if input.NuevoServicioConfirmado != "" {
		upd.NuevoServicioConfirmado = &input.NuevoServicioConfirmado
	}

	if input.NuevoNumeroTelefono != "" {
		upd.NuevoNumeroTelefono = &input.NuevoNumeroTelefono
	}
	if input.NuevoTelefonoE164 != nil {
		value, err := telefono.NormalizeE164(*input.NuevoTelefonoE164)
		if err != nil {
			return err
		}
		upd.NuevoTelefonoE164 = &value
		upd.NuevoTelefonoE164Set = true
	} else if input.NuevoNumeroTelefono != "" {
		upd.NuevoTelefonoE164Set = true
		if value, ok := telefono.TryNormalizeLegacy(input.NuevoNumeroTelefono); ok {
			upd.NuevoTelefonoE164 = &value
		}
	}

	if input.NuevoCliente != "" {
		cliente := strings.TrimSpace(input.NuevoCliente)
		upd.NuevoCliente = &cliente
	}

	if input.NuevoLocal != "" {
		local := strings.TrimSpace(input.NuevoLocal)
		upd.NuevoLocal = &local
	}

	upd.LimpiarPlanID = input.LimpiarPlanID
	if !input.LimpiarPlanID && input.NuevoPlanID != nil {
		upd.NuevoPlanID = input.NuevoPlanID
	}

	if input.NuevoTipo != "" {

		t := strings.ToUpper(strings.TrimSpace(input.NuevoTipo))
		upd.NuevoTipo = &t
	}

	if input.NuevoPrecio != nil {
		upd.NuevoPrecio = input.NuevoPrecio
	}

	/* COMENTADO HASTA QUE FRONTEND RECUPERE SERVICIOS DE LA BD
	if strings.TrimSpace(input.NuevoServicio) != "" {

		servicio, err := s.serviciosRepo.GetServicioByNombre(input.NuevoServicio)
		if err != nil {
			return err
		}

		upd.NuevoServicio = &input.NuevoServicio

		tipoFinal := strings.TrimSpace(servicio.TipoEspacio)

		if tipoFinal == "" {
			tipoFinal = strings.TrimSpace(input.NuevoTipo)
		}

		if tipoFinal != "" {
			tipoFinal = strings.ToUpper(tipoFinal)
			upd.NuevoTipo = &tipoFinal
		}

		if input.NuevoPrecio == nil {

			var precio float64

			_, err := fmt.Sscanf(servicio.Costo, "%f", &precio)
			if err != nil {
				return fmt.Errorf("Error al convertir precio del servicio")
			}

			upd.NuevoPrecio = &precio

		} else {

			upd.NuevoPrecio = input.NuevoPrecio
		}

	} else {

		if input.NuevoTipo != "" {

			t := strings.ToUpper(input.NuevoTipo)
			upd.NuevoTipo = &t
		}

		if input.NuevoPrecio != nil {
			upd.NuevoPrecio = input.NuevoPrecio
		}
	}
	*/

	if input.NuevasNotas != "" {
		upd.NuevasNotas = &input.NuevasNotas
	}

	// 1. Obtener datos actuales para completar campos faltantes en la validación
	current, err := s.repo.GetReservaByID(input.Id)
	if err != nil {
		if esReservaNoEncontrada(err) {
			return errors.New("No se pudo encontrar la reserva")
		}
		return errors.New("No se pudo recuperar la reserva")
	}
	// Solo al cambiar de paquete: guardar otros datos de una reserva ya imputada no vuelve a pedir el pago.
	if !input.LimpiarPlanID && input.NuevoPlanID != nil && (current.PlanID == nil || *current.PlanID != *input.NuevoPlanID) {
		if err := s.validarPaqueteUsable(*input.NuevoPlanID); err != nil {
			return err
		}
	}
	estadoActual, err := estadoReservaActual(current)
	if err != nil {
		return err
	}
	// La transacción del repositorio vuelve a leer y bloquear el estado actual;
	// así decide con los datos serializados si debe validar capacidad.
	// Una reserva COMPLETADO ya se cobró: cambiarle servicio o precio dejaría el
	// pago emitido sin forma de reconciliarse. Las AGENDADO sí se editan porque
	// recepción necesita reprogramar y corregir el servicio o paquete elegido.
	if estadoActual == "COMPLETADO" {
		return errors.New("no se puede editar una reserva completada")
	}
	upd.EstadoActualEsperado = estadoActual

	// Mover la reserva a otro dia: avisar si el cliente ya tiene otra ese dia (el PATCH es
	// siempre del panel interno, asi que no hace falta distinguir el formulario publico).
	if upd.NuevaFecha != nil && !input.ConfirmarDuplicado &&
		upd.NuevaFecha.Format("2006-01-02") != current.Fecha.Format("2006-01-02") {
		telefono := input.NuevoNumeroTelefono
		if telefono == "" {
			telefono = stringValue(current.NumeroTelefono)
		}
		if err := s.avisarReservaDuplicada(telefono, *upd.NuevaFecha, input.Id); err != nil {
			return err
		}
	}
	if strings.TrimSpace(input.NuevoEstado) != "" {
		estadoFinal, err := NormalizarEstadoReserva(input.NuevoEstado)
		if err != nil {
			return err
		}
		if estadoFinal != "AGENDADO" {
			return errors.New("esta operación solo permite confirmar una reserva; usa la operación de cambio de estado para otros estados")
		}
		if !canTransitionReservaEstado(estadoActual, estadoFinal) {
			return fmt.Errorf("transicion de estado invalida: %s -> %s", estadoActual, estadoFinal)
		}
		upd.NuevoEstado = &estadoFinal
		if s.sesionPaqueteAlAgendar() {
			upd.OnApplied = func(tx *sqlx.Tx) error { return pgsqlrepo.MarcarSesionPorReservaTx(tx, input.Id) }
		}
	}

	// Una reserva AGENDADO ya tiene servicio confirmado: si cambia el servicio
	// hay que mover con él el confirmado y el tipo de espacio, o la reserva
	// queda apuntando al espacio equivocado.
	if estadoActual == "AGENDADO" && upd.NuevoServicio != nil {
		if upd.NuevoServicioConfirmado == nil {
			upd.NuevoServicioConfirmado = upd.NuevoServicio
		}
		if upd.NuevoTipo == nil && s.serviciosRepo != nil {
			if servicio, err := s.serviciosRepo.GetServicioByNombre(*upd.NuevoServicio); err == nil && servicio != nil {
				if tipo := strings.ToUpper(strings.TrimSpace(servicio.TipoEspacio)); tipo != "" {
					upd.NuevoTipo = &tipo
				}
			}
		}
	}
	servicioCambio := upd.NuevoServicioConfirmado
	if servicioCambio == nil {
		servicioCambio = upd.NuevoServicio
	}
	upd.NuevoCostoVariable, upd.NuevoCostoVariableSet = s.modalidadCostoParaCambio(current, servicioCambio, upd.NuevoEstado != nil)
	if upd.NuevoCostoVariableSet && upd.NuevoCostoVariable != nil && *upd.NuevoCostoVariable && upd.NuevoPrecio == nil {
		upd.NuevoPrecioSet = true
	}

	// Reprogramar invalida la confirmación ya enviada: se devuelve al feed de
	// notificaciones para reavisar al cliente.
	upd.ResetNotificado = estadoActual == "AGENDADO" &&
		(upd.NuevaFecha != nil || upd.NuevaHoraDesde != nil || upd.NuevaHoraHasta != nil || upd.NuevoLocal != nil)

	// 1.1 coherencia de horas
	horaDesdeFinal := current.HoraDesde
	if upd.NuevaHoraDesde != nil {
		horaDesdeFinal = *upd.NuevaHoraDesde
	}

	horaHastaFinal := current.HoraHasta
	if upd.NuevaHoraHasta != nil {
		horaHastaFinal = *upd.NuevaHoraHasta
	}

	parseHora := func(h string) (time.Time, error) {

		if len(h) > 5 {
			h = h[:5]
		}

		t, err := time.Parse("15:04", h)
		if err != nil {
			t, err = time.Parse("15:4", h)
		}

		return t, err
	}

	hDesde, err := parseHora(horaDesdeFinal)
	if err != nil {
		return fmt.Errorf("Hora de inicio inválida")
	}

	hHasta, err := parseHora(horaHastaFinal)
	if err != nil {
		return fmt.Errorf("Hora de finalización inválida:")
	}

	if !hDesde.Before(hHasta) {
		return fmt.Errorf("La hora de inicio no puede ser igual o posterior a la hora de finalización")
	}

	// Campos para validación (prioridad al nuevo valor, fallback al actual).
	// El horario de atención depende del local destino, no del de origen.
	valLocal := input.NuevoLocal
	if valLocal == "" {
		valLocal = input.Local
	}
	if valLocal == "" {
		valLocal = current.LocalNombre
	}

	valFecha := upd.NuevaFecha
	if valFecha == nil {
		valFecha = &current.Fecha
	}

	valHoraDesde := input.NuevaHoraDesde
	if valHoraDesde == "" {
		valHoraDesde = current.HoraDesde
	}

	valHoraHasta := input.NuevaHoraHasta
	if valHoraHasta == "" {
		valHoraHasta = current.HoraHasta
	}

	if err := validarHorarioAtencion(valLocal, *valFecha, valHoraDesde, valHoraHasta); err != nil {
		return err
	}

	// 2. Ejecutar actualización en BD
	return s.repo.UpdateReserva(upd)
}

func (s *ReservasPGService) validarDisponibilidad(local string, fecha *time.Time, horaDesde, horaHasta, tipo string, excludeID *int) error {
	if local == "" || fecha == nil || horaDesde == "" || horaHasta == "" || tipo == "" {
		return nil // No hay suficiente info para validar, asumo ok o se validará en repo
	}

	// Obtener capacidades del local
	caps, err := s.repo.GetCapacidades(local)
	if err != nil {
		return err
	}
	var capacidad int
	tipoL := tipoNombreALetra(tipo)
	for _, c := range caps {
		if strings.EqualFold(c.TipoEspacio, tipoL) {
			capacidad = c.Capacidad
			break
		}
	}
	if capacidad == 0 {
		capacidad = 3 // fallback
	}

	// Obtener reservas existentes para ese día
	f := repository.FiltroReservasPG{
		LocalNombre: local,
		FechaDesde:  fecha,
		FechaHasta:  fecha,
		TipoEspacio: tipoL,
		SoloActivas: true,
	}
	reservas, err := s.repo.GetReservas(f)
	if err != nil {
		return err
	}

	// Contar ocupación en el rango solicitado
	// Convertir horas a minutos para comparar rangos
	toMin := func(h string) int {
		var hh, mm int
		fmt.Sscanf(h, "%d:%d", &hh, &mm)
		return hh*60 + mm
	}
	reqInicio := toMin(horaDesde)
	reqFin := toMin(horaHasta)

	// Mapa de minutos para contar solapamientos
	// Como son bloques de 60 min, podemos simplificar o usar un contador por slot
	maxOcupados := 0
	// Revisamos cada bloque de 1 minuto en el rango solicitado (o simplemente slots de 60 si son fijos)
	// Pero para ser robustos ante cualquier solapamiento:
	for m := reqInicio; m < reqFin; m++ {
		ocupadosEnMinuto := 0
		for _, r := range reservas {
			if excludeID != nil && r.ID == *excludeID {
				continue
			}
			if !reservaOcupaCapacidad(r) {
				continue
			}
			rInicio := toMin(r.HoraDesde)
			rFin := toMin(r.HoraHasta)
			if m >= rInicio && m < rFin {
				ocupadosEnMinuto++
			}
		}
		if ocupadosEnMinuto > maxOcupados {
			maxOcupados = ocupadosEnMinuto
		}
	}

	if maxOcupados >= capacidad {
		return fmt.Errorf("no hay espacios disponibles de tipo '%s' en ese horario (%d/%d ocupados)", tipoL, maxOcupados, capacidad)
	}

	return nil
}

// Helpers

func tipoNombreALetra(nombre string) string {
	switch strings.ToLower(nombre) {
	case "mesa":
		return "M"
	case "bicicleta":
		return "B"
	}
	return strings.ToUpper(nombre)
}

func sumar60Min(hora string) string {
	t, err := time.Parse("15:04", hora)
	if err != nil {
		t, _ = time.Parse("15:4", hora)
	}
	t = t.Add(60 * time.Minute)
	return fmt.Sprintf("%02d:%02d", t.Hour(), t.Minute())
}

func NormalizarEstadoReserva(raw string) (string, error) {
	estado := strings.ToUpper(strings.TrimSpace(raw))
	if estado == "" {
		return "PENDIENTE", nil
	}

	switch estado {
	case "PENDIENTE", "RECHAZADO", "AGENDADO", "COMPLETADO", "CANCELADO":
		return estado, nil
	default:
		return "", fmt.Errorf("estado invalido, valores permitidos: PENDIENTE, RECHAZADO, AGENDADO, COMPLETADO, CANCELADO")
	}
}

func filterReservasPorEstado(reservas []models.ReservaPGCompleta, estado string) []models.ReservaPGCompleta {
	if strings.TrimSpace(estado) == "" {
		return reservas
	}

	resultado := make([]models.ReservaPGCompleta, 0, len(reservas))
	for _, rv := range reservas {
		if rv.Estado != nil && strings.EqualFold(strings.TrimSpace(*rv.Estado), estado) {
			resultado = append(resultado, rv)
		}
	}
	return resultado
}

// reservaOcupaCapacidad aplica la regla de negocio: solo una reserva
// confirmada (AGENDADO) ocupa un ambiente.
func reservaOcupaCapacidad(reserva models.ReservaPGCompleta) bool {
	if reserva.Estado == nil {
		return false
	}

	estado := strings.ToUpper(strings.TrimSpace(*reserva.Estado))
	return estado == "AGENDADO"
}

func filterReservasQueOcupanCapacidad(reservas []models.ReservaPGCompleta) []models.ReservaPGCompleta {
	resultado := make([]models.ReservaPGCompleta, 0, len(reservas))
	for _, reserva := range reservas {
		if reservaOcupaCapacidad(reserva) {
			resultado = append(resultado, reserva)
		}
	}
	return resultado
}

func filterReservasOcupadasPorEstado(reservas []models.ReservaPGCompleta, estado string) []models.ReservaPGCompleta {
	resultado := make([]models.ReservaPGCompleta, 0, len(reservas))
	for _, rv := range filterReservasPorEstado(reservas, estado) {
		if strings.TrimSpace(rv.Cliente) != "" {
			resultado = append(resultado, rv)
		}
	}
	return resultado
}

func estadoReservaActual(rv *models.ReservaPGCompleta) (string, error) {
	if rv == nil || rv.Estado == nil {
		return "PENDIENTE", nil
	}
	return NormalizarEstadoReserva(*rv.Estado)
}

func canTransitionReservaEstado(actual, siguiente string) bool {
	if actual == siguiente {
		return true
	}

	switch actual {
	case "PENDIENTE":
		return siguiente == "RECHAZADO" || siguiente == "AGENDADO"
	case "RECHAZADO":
		return siguiente == "PENDIENTE"
	case "AGENDADO":
		return siguiente == "COMPLETADO" || siguiente == "CANCELADO"
	case "COMPLETADO", "CANCELADO":
		return false
	default:
		return false
	}
}

func normalizarMotivoCancelacion(raw string) (string, error) {
	switch tipo := strings.ToUpper(strings.TrimSpace(raw)); tipo {
	case "INASISTENCIA", "REPROGRAMACION", "SOLICITUD_CLIENTE", "OPERATIVO_LOCAL", "OTRO":
		return tipo, nil
	default:
		return "", errors.New("motivo_cancelacion_tipo invalido")
	}
}

func esReservaNoEncontrada(err error) bool {
	if err == nil {
		return false
	}

	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "reserva no encontrada") ||
		strings.Contains(msg, "no rows in result set")
}

func inicioSemana(fecha time.Time) time.Time {
	weekday := int(fecha.Weekday())
	if weekday == 0 {
		weekday = 7
	}
	return fecha.AddDate(0, 0, -(weekday - 1))
}

func stringValue(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}
