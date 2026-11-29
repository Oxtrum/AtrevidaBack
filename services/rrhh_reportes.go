package services

import (
	"errors"
	"math"
	"sort"
	"strconv"
	"strings"
	"time"

	"atrevida-agenda-api/models"
	pgsqlrepo "atrevida-agenda-api/repositories/pgsql"
)

const (
	PeriodoSemanal   = "semanal"
	PeriodoQuincenal = "quincenal"
	PeriodoMensual   = "mensual"
)

const fechaISO = "2006-01-02"

// rangoPeriodoReporte devuelve el periodo que contiene a fecha y el periodo anterior equivalente.
// Semanal: lunes a domingo. Quincenal: del 1 al 15 y del 16 a fin de mes. Mensual: el mes calendario.
func rangoPeriodoReporte(periodo string, fecha time.Time) (desde, hasta, antDesde, antHasta time.Time, err error) {
	f := time.Date(fecha.Year(), fecha.Month(), fecha.Day(), 0, 0, 0, 0, time.UTC)
	finDeMes := func(t time.Time) time.Time {
		return time.Date(t.Year(), t.Month()+1, 0, 0, 0, 0, 0, time.UTC)
	}
	inicioDeMes := func(t time.Time) time.Time {
		return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC)
	}
	switch periodo {
	case PeriodoSemanal:
		// time.Weekday: domingo = 0; se corre para que la semana empiece el lunes.
		desde = f.AddDate(0, 0, -((int(f.Weekday()) + 6) % 7))
		hasta = desde.AddDate(0, 0, 6)
		antDesde, antHasta = desde.AddDate(0, 0, -7), hasta.AddDate(0, 0, -7)
	case PeriodoQuincenal:
		if f.Day() <= 15 {
			desde = inicioDeMes(f)
			hasta = desde.AddDate(0, 0, 14)
			antHasta = desde.AddDate(0, 0, -1)
			antDesde = time.Date(antHasta.Year(), antHasta.Month(), 16, 0, 0, 0, 0, time.UTC)
		} else {
			desde = time.Date(f.Year(), f.Month(), 16, 0, 0, 0, 0, time.UTC)
			hasta = finDeMes(f)
			antDesde = inicioDeMes(f)
			antHasta = antDesde.AddDate(0, 0, 14)
		}
	case PeriodoMensual:
		desde, hasta = inicioDeMes(f), finDeMes(f)
		antHasta = desde.AddDate(0, 0, -1)
		antDesde = inicioDeMes(antHasta)
	default:
		err = errors.New("periodo debe ser semanal, quincenal o mensual")
	}
	return
}

func variacionPct(actual, anterior int) *float64 {
	if anterior <= 0 {
		return nil
	}
	v := redondear1(float64(actual-anterior) / float64(anterior) * 100)
	return &v
}

// clavePersonal identifica a quien atendio: el empleado de RRHH o, si solo se escribio un nombre, ese nombre.
func clavePersonal(f pgsqlrepo.AtencionReporteFila) string {
	if f.PersonaClave != "" {
		return f.PersonaClave
	}
	if f.EmpleadoID != nil {
		return "e" + strconv.Itoa(*f.EmpleadoID)
	}
	return "n" + strings.ToLower(strings.Join(strings.Fields(f.Nombre), " "))
}

func claveLocal(f pgsqlrepo.AtencionReporteFila) string {
	if f.LocalID != nil {
		return "l" + strconv.Itoa(*f.LocalID)
	}
	return "n" + strings.ToLower(f.LocalNombre)
}

type acumPersonal struct {
	fila       pgsqlrepo.AtencionReporteFila
	atenciones int
	minutos    float64
	conHorario int
	// Minutos segun el tiempo del servicio en el catalogo y atenciones cuyo servicio no tiene tiempo.
	minutosServicio float64
	sinDuracion     int
	dias            map[string]bool
	clientes        map[string]bool
	servicios       map[string]*acumServicio
	locales         map[string]bool
	ultimaFecha     string
}

// acumServicio cuenta un servicio agrupado por su clave y como se escribio cada vez.
type acumServicio struct {
	n         int
	variantes map[string]int
}

// nombre es la escritura que mas se repite; en empate, la primera en orden alfabetico.
func (s *acumServicio) nombre() string {
	mejor, veces := "", 0
	for v, n := range s.variantes {
		if n > veces || (n == veces && v < mejor) {
			mejor, veces = v, n
		}
	}
	return mejor
}

// agregarServicio suma el servicio de la atencion bajo su clave, para que "Masaje" y "masaje " cuenten juntos.
func (p *acumPersonal) agregarServicio(f pgsqlrepo.AtencionReporteFila) {
	clave := f.ServicioClave
	if clave == "" {
		clave = "s:" + strings.ToLower(strings.Join(strings.Fields(f.Servicio), " "))
	}
	s := p.servicios[clave]
	if s == nil {
		s = &acumServicio{variantes: map[string]int{}}
		p.servicios[clave] = s
	}
	s.n++
	s.variantes[f.Servicio]++
}

// bloqueAtenciones calcula las metricas de un ambito a partir de sus atenciones y las del periodo anterior.
func bloqueAtenciones(localID *int, localNombre string, actual, anterior []pgsqlrepo.AtencionReporteFila) models.ReporteAtencionesBloque {
	b := models.ReporteAtencionesBloque{
		LocalID: localID, LocalNombre: localNombre,
		Ranking: []models.PersonalAtenciones{}, Serie: []models.AtencionesDia{}, Registradores: []models.RegistradorAtenciones{},
	}

	antPorPersona := map[string]int{}
	for _, f := range anterior {
		antPorPersona[clavePersonal(f)]++
	}

	personas := map[string]*acumPersonal{}
	orden := []string{}
	porDia := map[string]int{}
	clientes := map[string]bool{}
	registradores := map[string]int{}
	var minutos, minutosServicio float64
	conHorario, sinDuracion := 0, 0

	for _, f := range actual {
		k := clavePersonal(f)
		p := personas[k]
		if p == nil {
			p = &acumPersonal{fila: f, dias: map[string]bool{}, clientes: map[string]bool{}, servicios: map[string]*acumServicio{}, locales: map[string]bool{}}
			personas[k] = p
			orden = append(orden, k)
		}
		dia := f.Fecha.Format(fechaISO)
		p.atenciones++
		p.dias[dia] = true
		p.clientes[f.Cliente] = true
		p.locales[f.LocalNombre] = true
		if f.Servicio != "" {
			p.agregarServicio(f)
		}
		if dia > p.ultimaFecha {
			p.ultimaFecha = dia
		}
		if f.Minutos != nil && *f.Minutos > 0 {
			p.minutos += *f.Minutos
			p.conHorario++
			minutos += *f.Minutos
			conHorario++
		}
		if f.MinutosServicio != nil && *f.MinutosServicio > 0 {
			p.minutosServicio += *f.MinutosServicio
			minutosServicio += *f.MinutosServicio
		} else {
			p.sinDuracion++
			sinDuracion++
		}
		porDia[dia]++
		clientes[f.Cliente] = true
		registradores[f.RegistradoPor]++
	}

	total := len(actual)
	for _, k := range orden {
		p := personas[k]
		fila := models.PersonalAtenciones{
			PersonaClave: k, EmpleadoID: p.fila.EmpleadoID, Nombre: p.fila.Nombre, Cargo: p.fila.Cargo,
			Locales:             strings.Join(clavesOrdenadas(p.locales), ", "),
			Atenciones:          p.atenciones,
			ParticipacionPct:    redondear1(float64(p.atenciones) / float64(total) * 100),
			AtencionesAnterior:  antPorPersona[k],
			VariacionPct:        variacionPct(p.atenciones, antPorPersona[k]),
			DiasTrabajados:      len(p.dias),
			PromedioPorDia:      redondear1(float64(p.atenciones) / float64(len(p.dias))),
			ClientesDistintos:   len(p.clientes),
			MinutosAtendidos:    int(math.Round(p.minutos)),
			MinutosServicio:     int(math.Round(p.minutosServicio)),
			SinDuracionServicio: p.sinDuracion,
			ServiciosDistintos:  len(p.servicios),
			UltimaAtencion:      p.ultimaFecha,
		}
		if p.conHorario > 0 {
			fila.DuracionPromedioMin = redondear1(p.minutos / float64(p.conHorario))
		}
		menos, menosN := "", 0
		for _, sv := range p.servicios {
			servicio := sv.nombre()
			if sv.n > fila.ServicioTopCantidad || (sv.n == fila.ServicioTopCantidad && servicio < fila.ServicioTop) {
				fila.ServicioTop, fila.ServicioTopCantidad = servicio, sv.n
			}
			if menosN == 0 || sv.n < menosN || (sv.n == menosN && servicio < menos) {
				menos, menosN = servicio, sv.n
			}
		}
		// Con un solo servicio, el mas y el menos realizado serian el mismo: no se repite.
		if len(p.servicios) > 1 {
			fila.ServicioMenos, fila.ServicioMenosCantidad = menos, menosN
		}
		b.Ranking = append(b.Ranking, fila)
	}
	sort.SliceStable(b.Ranking, func(i, j int) bool {
		x, y := b.Ranking[i], b.Ranking[j]
		if x.Atenciones != y.Atenciones {
			return x.Atenciones > y.Atenciones
		}
		if x.MinutosAtendidos != y.MinutosAtendidos {
			return x.MinutosAtendidos > y.MinutosAtendidos
		}
		return strings.ToLower(x.Nombre) < strings.ToLower(y.Nombre)
	})
	for i := range b.Ranking {
		b.Ranking[i].Posicion = i + 1
	}

	for _, dia := range clavesOrdenadas(porDia) {
		b.Serie = append(b.Serie, models.AtencionesDia{Fecha: dia, Atenciones: porDia[dia]})
	}
	for _, usuario := range clavesOrdenadas(registradores) {
		b.Registradores = append(b.Registradores, models.RegistradorAtenciones{
			Usuario: usuario, Registros: registradores[usuario],
			ParticipacionPct: redondear1(float64(registradores[usuario]) / float64(total) * 100),
		})
	}
	sort.SliceStable(b.Registradores, func(i, j int) bool { return b.Registradores[i].Registros > b.Registradores[j].Registros })

	b.Resumen = models.ResumenAtencionesRRHH{
		Atenciones: total, AtencionesAnterior: len(anterior), VariacionPct: variacionPct(total, len(anterior)),
		Personal: len(personas), DiasConAtencion: len(porDia), ClientesDistintos: len(clientes),
		MinutosAtendidos: int(math.Round(minutos)), SinHorario: total - conHorario,
		MinutosServicio: int(math.Round(minutosServicio)), SinDuracionServicio: sinDuracion,
	}
	if len(porDia) > 0 {
		b.Resumen.PromedioDiario = redondear1(float64(total) / float64(len(porDia)))
	}
	if len(personas) > 0 {
		b.Resumen.PromedioPorPersona = redondear1(float64(total) / float64(len(personas)))
	}
	if conHorario > 0 {
		b.Resumen.DuracionPromedioMin = redondear1(minutos / float64(conHorario))
	}
	return b
}

func clavesOrdenadas[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// construirReporteAtenciones arma el bloque general y uno por local con atenciones en el periodo.
func construirReporteAtenciones(actual, anterior []pgsqlrepo.AtencionReporteFila) (models.ReporteAtencionesBloque, []models.ReporteAtencionesBloque) {
	general := bloqueAtenciones(nil, "General", actual, anterior)

	type grupo struct {
		id               *int
		nombre           string
		actual, anterior []pgsqlrepo.AtencionReporteFila
	}
	grupos := map[string]*grupo{}
	orden := []string{}
	for _, f := range actual {
		k := claveLocal(f)
		if grupos[k] == nil {
			grupos[k] = &grupo{id: f.LocalID, nombre: f.LocalNombre}
			orden = append(orden, k)
		}
		grupos[k].actual = append(grupos[k].actual, f)
	}
	for _, f := range anterior {
		if g := grupos[claveLocal(f)]; g != nil {
			g.anterior = append(g.anterior, f)
		}
	}
	locales := make([]models.ReporteAtencionesBloque, 0, len(orden))
	for _, k := range orden {
		g := grupos[k]
		locales = append(locales, bloqueAtenciones(g.id, g.nombre, g.actual, g.anterior))
	}
	sort.SliceStable(locales, func(i, j int) bool {
		if locales[i].Resumen.Atenciones != locales[j].Resumen.Atenciones {
			return locales[i].Resumen.Atenciones > locales[j].Resumen.Atenciones
		}
		return locales[i].LocalNombre < locales[j].LocalNombre
	})
	return general, locales
}

// ReporteAtenciones devuelve el reporte de personal del periodo (semanal, quincenal o mensual) que contiene a fecha.
// Sin fecha usa hoy en la zona horaria configurada.
func (s *RRHHService) ReporteAtenciones(periodo, fecha string) (*models.ReporteAtencionesRRHH, error) {
	periodo, desde, hasta, antDesde, antHasta, err := s.periodoReporte(periodo, fecha)
	if err != nil {
		return nil, err
	}
	actual, err := s.repo.AtencionesParaReporte(desde, hasta)
	if err != nil {
		return nil, err
	}
	anterior, err := s.repo.AtencionesParaReporte(antDesde, antHasta)
	if err != nil {
		return nil, err
	}
	general, locales := construirReporteAtenciones(actual, anterior)
	return &models.ReporteAtencionesRRHH{
		Periodo: periodo,
		Desde:   desde.Format(fechaISO), Hasta: hasta.Format(fechaISO),
		DesdeAnterior: antDesde.Format(fechaISO), HastaAnterior: antHasta.Format(fechaISO),
		General: general, Locales: locales,
	}, nil
}

// periodoReporte normaliza el periodo (mensual por defecto) y devuelve su rango y el del periodo anterior.
// Sin fecha usa hoy en la zona horaria configurada.
func (s *RRHHService) periodoReporte(periodo, fecha string) (p string, desde, hasta, antDesde, antHasta time.Time, err error) {
	p = strings.ToLower(strings.TrimSpace(periodo))
	if p == "" {
		p = PeriodoMensual
	}
	var ref time.Time
	if fecha = strings.TrimSpace(fecha); fecha == "" {
		cfg, cfgErr := s.config.Snapshot()
		if cfgErr != nil {
			err = cfgErr
			return
		}
		ref = cfg.Hoy()
	} else {
		t, parseErr := time.Parse(fechaISO, fecha)
		if parseErr != nil {
			err = errors.New("fecha debe tener formato YYYY-MM-DD")
			return
		}
		ref = t
	}
	desde, hasta, antDesde, antHasta, err = rangoPeriodoReporte(p, ref)
	return
}

// ServiciosPersonalOrdenables son las columnas por las que se puede ordenar la tabla de servicios por personal.
var ServiciosPersonalOrdenables = pgsqlrepo.ServiciosPersonalOrdenables

// AtencionesPersonaOrdenables son las columnas por las que se puede ordenar el detalle de atenciones de una persona.
var AtencionesPersonaOrdenables = pgsqlrepo.AtencionesPersonaOrdenables

// FiltroReportePersonal son los filtros comunes de los reportes paginados de personal.
type FiltroReportePersonal struct {
	Periodo string
	Fecha   string
	// LocalID nil = todos los locales.
	LocalID *int
	// Persona "" = todas (obligatoria en el detalle de atenciones).
	Persona string
	// Servicio "" = todos.
	Servicio   string
	Busqueda   string
	OrdenarPor string
	OrdenDesc  bool
	// Limit es cuantas filas leer desde Offset; 0 = todas.
	Limit  int
	Offset int
	// Contar pide ademas el total de filas con estos filtros.
	Contar bool
}

func (f FiltroReportePersonal) validar(personaObligatoria bool) error {
	if f.LocalID != nil && *f.LocalID <= 0 {
		return errors.New("local_id invalido")
	}
	if f.Offset < 0 || f.Limit < 0 {
		return errors.New("paginacion invalida")
	}
	if f.Persona == "" && personaObligatoria {
		return errors.New("persona es obligatoria")
	}
	if f.Persona != "" && !pgsqlrepo.ValidarPersonaClave(f.Persona) {
		return errors.New("persona invalida: usa la persona_clave del reporte")
	}
	if f.Servicio != "" && !pgsqlrepo.ValidarServicioClave(f.Servicio) {
		return errors.New("servicio invalido: usa la servicio_clave del reporte")
	}
	return nil
}

func minutosEnteros(m *float64) *int {
	if m == nil {
		return nil
	}
	v := int(math.Round(*m))
	return &v
}

// ServiciosPorPersonal devuelve una pagina de la tabla persona × servicio del periodo y el total de filas
// (solo si se pide). Cada fila dice cuantas veces la persona realizo el servicio; nada se agrupa en "otros".
func (s *RRHHService) ServiciosPorPersonal(f FiltroReportePersonal) (*models.ServiciosPersonalRRHH, int, error) {
	if err := f.validar(false); err != nil {
		return nil, 0, err
	}
	periodo, desde, hasta, antDesde, antHasta, err := s.periodoReporte(f.Periodo, f.Fecha)
	if err != nil {
		return nil, 0, err
	}
	filas, total, err := s.repo.ServiciosPorPersonal(pgsqlrepo.FiltroServiciosPersonal{
		Desde: desde, Hasta: hasta, AntDesde: antDesde, AntHasta: antHasta,
		LocalID: f.LocalID, PersonaClave: f.Persona, ServicioClave: f.Servicio, Busqueda: f.Busqueda,
		OrdenarPor: f.OrdenarPor, OrdenDesc: f.OrdenDesc, Limit: f.Limit, Offset: f.Offset,
	}, f.Contar)
	if err != nil {
		return nil, 0, err
	}
	out := &models.ServiciosPersonalRRHH{
		Periodo: periodo, Desde: desde.Format(fechaISO), Hasta: hasta.Format(fechaISO),
		DesdeAnterior: antDesde.Format(fechaISO), HastaAnterior: antHasta.Format(fechaISO),
		Filas: make([]models.ServicioPersonal, 0, len(filas)),
	}
	for _, r := range filas {
		fila := models.ServicioPersonal{
			PersonaClave: r.PersonaClave, EmpleadoID: r.EmpleadoID, Nombre: r.Nombre, Cargo: r.Cargo, Locales: r.Locales,
			ServicioClave: r.ServicioClave, Servicio: r.Servicio, Cantidad: r.Cantidad, TotalPersona: r.TotalPersona,
			ParticipacionPct: r.ParticipacionPct, CantidadAnterior: r.CantidadAnterior, VariacionPct: r.VariacionPct,
			ClientesDistintos: r.ClientesDistintos, MinutosAtendidos: int(math.Round(r.MinutosAtendidos)),
			UltimaAtencion:  r.UltimaAtencion.Format(fechaISO),
			MinutosServicio: int(math.Round(r.MinutosServicio)), DuracionServicioMin: minutosEnteros(r.DuracionServicioMin),
			SinDuracionServicio: r.SinDuracionServicio,
		}
		if r.DuracionPromedioMin != nil {
			fila.DuracionPromedioMin = redondear1(*r.DuracionPromedioMin)
		}
		out.Filas = append(out.Filas, fila)
	}
	return out, total, nil
}

// AtencionesDePersona devuelve una pagina de las atenciones de una persona en el periodo y el total de filas
// (solo si se pide), de la mas reciente a la mas antigua salvo que se pida otro orden.
func (s *RRHHService) AtencionesDePersona(f FiltroReportePersonal) (*models.AtencionesPersonaRRHH, int, error) {
	if err := f.validar(true); err != nil {
		return nil, 0, err
	}
	periodo, desde, hasta, _, _, err := s.periodoReporte(f.Periodo, f.Fecha)
	if err != nil {
		return nil, 0, err
	}
	filas, total, err := s.repo.AtencionesDePersona(pgsqlrepo.FiltroAtencionesPersona{
		Desde: desde, Hasta: hasta, LocalID: f.LocalID, PersonaClave: f.Persona, ServicioClave: f.Servicio,
		Busqueda: f.Busqueda, OrdenarPor: f.OrdenarPor, OrdenDesc: f.OrdenDesc, Limit: f.Limit, Offset: f.Offset,
	}, f.Contar)
	if err != nil {
		return nil, 0, err
	}
	out := &models.AtencionesPersonaRRHH{
		Periodo: periodo, Desde: desde.Format(fechaISO), Hasta: hasta.Format(fechaISO),
		Atenciones: make([]models.AtencionPersona, 0, len(filas)),
	}
	for _, r := range filas {
		out.Atenciones = append(out.Atenciones, models.AtencionPersona{
			AtencionID: r.AtencionID, ReservaID: r.ReservaID, Fecha: r.Fecha.Format(fechaISO),
			HoraInicio: r.HoraInicio, HoraFin: r.HoraFin, Minutos: minutosEnteros(r.Minutos), MinutosServicio: minutosEnteros(r.MinutosServicio),
			ClienteID: r.ClienteID, ClienteNombre: r.ClienteNombre, Servicio: r.Servicio, ServicioClave: r.ServicioClave,
			LocalID: r.LocalID, LocalNombre: r.LocalNombre, RegistradoPor: r.RegistradoPor,
		})
	}
	return out, total, nil
}

// RankingServiciosOrdenables son las columnas por las que se puede ordenar la tabla por servicio.
var RankingServiciosOrdenables = pgsqlrepo.RankingServiciosOrdenables

// RankingServicios devuelve una pagina de la tabla por servicio del periodo (una fila por servicio, con quien lo
// atendio mas y menos) y el total de filas (solo si se pide). Nada se agrupa en "otros".
func (s *RRHHService) RankingServicios(f FiltroReportePersonal) (*models.RankingServiciosRRHH, int, error) {
	if err := f.validar(false); err != nil {
		return nil, 0, err
	}
	periodo, desde, hasta, antDesde, antHasta, err := s.periodoReporte(f.Periodo, f.Fecha)
	if err != nil {
		return nil, 0, err
	}
	filas, total, err := s.repo.RankingServicios(pgsqlrepo.FiltroRankingServicios{
		Desde: desde, Hasta: hasta, AntDesde: antDesde, AntHasta: antHasta,
		LocalID: f.LocalID, PersonaClave: f.Persona, ServicioClave: f.Servicio, Busqueda: f.Busqueda,
		OrdenarPor: f.OrdenarPor, OrdenDesc: f.OrdenDesc, Limit: f.Limit, Offset: f.Offset,
	}, f.Contar)
	if err != nil {
		return nil, 0, err
	}
	out := &models.RankingServiciosRRHH{
		Periodo: periodo, Desde: desde.Format(fechaISO), Hasta: hasta.Format(fechaISO),
		DesdeAnterior: antDesde.Format(fechaISO), HastaAnterior: antHasta.Format(fechaISO),
		Filas: make([]models.ServicioRanking, 0, len(filas)),
	}
	for _, r := range filas {
		out.Filas = append(out.Filas, models.ServicioRanking{
			ServicioClave: r.ServicioClave, Servicio: r.Servicio, DuracionServicioMin: minutosEnteros(r.DuracionServicioMin),
			Atenciones: r.Atenciones, ParticipacionPct: r.ParticipacionPct,
			AtencionesAnterior: r.AtencionesAnterior, VariacionPct: r.VariacionPct,
			MinutosServicio: int(math.Round(r.MinutosServicio)), SinDuracionServicio: r.SinDuracionServicio,
			Personas: r.Personas, ClientesDistintos: r.ClientesDistintos,
			TopPersonaClave: r.TopPersonaClave, TopEmpleadoID: r.TopEmpleadoID, TopNombre: r.TopNombre, TopCargo: r.TopCargo,
			TopCantidad: r.TopCantidad, TopParticipacionPct: r.TopParticipacionPct,
			MenosPersonaClave: r.MenosPersonaClave, MenosEmpleadoID: r.MenosEmpleadoID, MenosNombre: r.MenosNombre,
			MenosCargo: r.MenosCargo, MenosCantidad: r.MenosCantidad,
			UltimaAtencion: r.UltimaAtencion.Format(fechaISO),
		})
	}
	return out, total, nil
}
