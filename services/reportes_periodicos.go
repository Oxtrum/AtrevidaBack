package services

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"atrevida-agenda-api/models"
	pgsqlrepo "atrevida-agenda-api/repositories/pgsql"
)

// VersionReportePeriodico es la version del formato del JSON del reporte periodico.
const VersionReportePeriodico = 3

// datosReporteStore lee las filas del reporte; lo cumple *pgsqlrepo.ReportesDatosRepo.
type datosReporteStore interface {
	Cargar(ctx context.Context, desde, hasta time.Time, zona string) (*pgsqlrepo.DatosReporte, error)
}

// ReportesPeriodicosService arma el reporte gerencial diario, semanal o mensual. Lee todo en una sola transaccion
// (ReportesDatosRepo) y calcula en memoria cada periodo, comparacion, local y persona: el tiempo no crece con la
// cantidad de comparaciones ni de locales.
type ReportesPeriodicosService struct {
	datos  datosReporteStore
	config ConfigSource
	// PonerAlDia corre antes de leer (gastos fijos y planillas vencidas), como el reporte financiero del panel.
	PonerAlDia []func() (int, error)
	// Ahora es el reloj; solo se cambia en pruebas.
	Ahora func() time.Time
}

func NewReportesPeriodicosService(datos datosReporteStore, config ConfigSource) *ReportesPeriodicosService {
	return &ReportesPeriodicosService{datos: datos, config: config, Ahora: time.Now}
}

// GenerarReporte arma el reporte del tipo dado que contiene a fecha (YYYY-MM-DD; vacia = hoy en la zona del negocio).
func (s *ReportesPeriodicosService) GenerarReporte(tipo, fecha string) (*models.ReportePeriodico, error) {
	return s.GenerarReporteCtx(context.Background(), tipo, fecha)
}

// GenerarReporteCtx es GenerarReporte con un contexto que corta la lectura si se acaba el tiempo.
func (s *ReportesPeriodicosService) GenerarReporteCtx(ctx context.Context, tipo, fecha string) (*models.ReportePeriodico, error) {
	tipo, err := NormalizarTipoReporte(tipo)
	if err != nil {
		return nil, err
	}
	cfg, err := s.config.Snapshot()
	if err != nil {
		return nil, err
	}
	ahora := s.Ahora().In(cfg.Ubicacion())
	hoy := soloFecha(ahora)
	ref := hoy
	if fecha = strings.TrimSpace(fecha); fecha != "" {
		if ref, err = time.Parse(fechaISO, fecha); err != nil {
			return nil, errors.New("fecha debe tener formato YYYY-MM-DD")
		}
		if ref.After(hoy) {
			return nil, errors.New("fecha no puede ser futura")
		}
	}
	plan, err := planificarReporte(tipo, ref)
	if err != nil {
		return nil, err
	}
	for _, f := range s.PonerAlDia {
		if _, err := f(); err != nil {
			return nil, err
		}
	}
	desde, hasta := lapsoDelPlan(plan)
	datos, err := s.datos.Cargar(ctx, desde, hasta, cfg.ZonaHoraria)
	if err != nil {
		return nil, err
	}
	return armarReporte(plan, datos, cfg, ahora), nil
}

// lapsoDelPlan es el rango de fechas que cubre todo lo que muestra el reporte: el periodo, las comparaciones, la
// tendencia y, en el diario y el semanal, el mes en curso y el mes anterior completo.
func lapsoDelPlan(p planReporte) (time.Time, time.Time) {
	desde, hasta := p.actual.desde, p.actual.hasta
	extender := func(r rangoFechas) {
		if r.desde.Before(desde) {
			desde = r.desde
		}
		if r.hasta.After(hasta) {
			hasta = r.hasta
		}
	}
	for _, c := range p.comparaciones {
		extender(c.rangoFechas)
	}
	for _, f := range p.tendencia {
		extender(f.rangoFechas)
	}
	if p.tipo != ReporteMensual {
		extender(rangoFechas{inicioMes(inicioMes(p.actual.hasta).AddDate(0, 0, -1)), p.actual.hasta})
	}
	return desde, hasta
}

// ── Calculos sobre las filas ────────────────────────────────────────────────────

func enRango(t time.Time, r rangoFechas) bool {
	f := soloFecha(t)
	return !f.Before(r.desde) && !f.After(r.hasta)
}

func mismoID(a, b *int) bool { return (a == nil && b == nil) || (a != nil && b != nil && *a == *b) }

// filtroLocal: nil = todos los locales (incluye lo que no tiene local); si no, solo ese local.
type filtroLocal struct{ id *int }

func (f filtroLocal) acepta(local *int) bool { return f.id == nil || mismoID(f.id, local) }

// finanzasRango son los totales de dinero de un rango (mismas reglas que /bd/reportes/financiero).
type finanzasRango struct {
	ventas, otros, fijos, variables, pendientes float64
	pagos                                       int
	descuentos                                  float64
}

func (f finanzasRango) ingresos() float64 { return f.ventas + f.otros }
func (f finanzasRango) egresos() float64  { return f.fijos + f.variables }
func (f finanzasRango) utilidad() float64 { return f.ingresos() - f.egresos() }
func (f finanzasRango) margen() float64 {
	if f.ingresos() <= 0 {
		return 0
	}
	return redondear1(f.utilidad() / f.ingresos() * 100)
}
func (f finanzasRango) ticket() float64 {
	if f.pagos == 0 {
		return 0
	}
	return redondearMonto(f.ventas / float64(f.pagos))
}

func finanzasDe(d *pgsqlrepo.DatosReporte, r rangoFechas, fl filtroLocal) finanzasRango {
	var f finanzasRango
	for _, p := range d.Pagos {
		if enRango(p.Dia, r) && fl.acepta(p.LocalID) {
			f.ventas += p.Total
			f.descuentos += p.Descuento
			f.pagos++
		}
	}
	for _, m := range d.Movimientos {
		if !enRango(m.Fecha, r) || !fl.acepta(m.LocalID) {
			continue
		}
		switch {
		case m.Naturaleza == "INGRESO" && m.Estado == "PAGADO":
			f.otros += m.Monto
		case m.Naturaleza == "EGRESO" && m.Clase == "FIJO" && m.Estado == "PAGADO":
			f.fijos += m.Monto
		case m.Naturaleza == "EGRESO" && m.Clase == "VARIABLE" && m.Estado == "PAGADO":
			f.variables += m.Monto
		case m.Naturaleza == "EGRESO" && m.Estado == "PENDIENTE":
			f.pendientes += m.Monto
		}
	}
	return f
}

// generales son los egresos sin local (no se reparten entre locales).
func gastosGenerales(d *pgsqlrepo.DatosReporte, r rangoFechas) float64 {
	total := 0.0
	for _, m := range d.Movimientos {
		if m.LocalID == nil && enRango(m.Fecha, r) && m.Naturaleza == "EGRESO" && m.Estado == "PAGADO" {
			total += m.Monto
		}
	}
	return total
}

var lineasNegocio = []struct{ clave, nombre string }{
	{"servicios", "Servicios"},
	{"paquetes", "Paquetes"},
	{"productos", "Productos e insumos"},
	{"cobros_cuenta", "Cobros a cuenta de clientes"},
	{"otros", "Otros conceptos"},
}

// mezclaPorLinea reparte lo cobrado por linea de negocio: las lineas del detalle (netas de su parte del descuento),
// los cobros a cuenta (sin detalle) y lo que no tiene detalle.
func mezclaPorLinea(d *pgsqlrepo.DatosReporte, r rangoFechas) (map[string]float64, map[string]int) {
	montos, cantidades := map[string]float64{}, map[string]int{}
	pagos := map[int]pgsqlrepo.PagoReporteFila{}
	for _, p := range d.Pagos {
		if enRango(p.Dia, r) {
			pagos[p.ID] = p
		}
	}
	cubierto := map[int]float64{}
	for _, l := range d.Lineas {
		p, ok := pagos[l.PagoID]
		if !ok || p.EsAbono {
			continue
		}
		clave := "otros"
		switch l.Tipo {
		case "SERVICIO":
			clave = "servicios"
		case "PAQUETE":
			clave = "paquetes"
		case "INSUMO":
			clave = "productos"
		}
		neto := l.Subtotal - l.Descuento
		montos[clave] += neto
		cantidades[clave] += l.Cantidad
		cubierto[l.PagoID] += neto
	}
	for id, p := range pagos {
		if p.EsAbono {
			montos["cobros_cuenta"] += p.Total
			cantidades["cobros_cuenta"]++
			continue
		}
		// Lo que el detalle no explica (redondeos o cobros sin detalle) va a otros conceptos.
		if resto := p.Total - cubierto[id]; math.Abs(resto) >= 0.005 {
			montos["otros"] += resto
		}
	}
	return montos, cantidades
}

func porMetodo(d *pgsqlrepo.DatosReporte, r rangoFechas) (map[string]float64, map[string]int) {
	montos, cantidades := map[string]float64{}, map[string]int{}
	for _, p := range d.Pagos {
		if enRango(p.Dia, r) {
			montos[p.TipoPago] += p.Total
			cantidades[p.TipoPago]++
		}
	}
	return montos, cantidades
}

type claveCategoria struct{ categoria, clase string }

func egresosPorCategoria(d *pgsqlrepo.DatosReporte, r rangoFechas) map[claveCategoria]float64 {
	out := map[claveCategoria]float64{}
	for _, m := range d.Movimientos {
		if m.Naturaleza == "EGRESO" && m.Estado == "PAGADO" && enRango(m.Fecha, r) {
			out[claveCategoria{m.Categoria, m.Clase}] += m.Monto
		}
	}
	return out
}

func costoInsumos(d *pgsqlrepo.DatosReporte, r rangoFechas, fl filtroLocal) float64 {
	total := 0.0
	for _, c := range d.Consumos {
		if enRango(c.Dia, r) && fl.acepta(c.LocalID) {
			total += c.Costo
		}
	}
	return total
}

// ── Personal ────────────────────────────────────────────────────────────────────

type acumPersona struct {
	clave, nombre, cargo string
	empleadoID           *int
	atenciones           int
	produccion           float64
	minutos              float64
	dias                 map[string]bool
	clientes             map[string]bool
	servicios            map[string]int
	nombresServicio      map[string]string
	locales              map[string]bool
	sinValor             int
}

func acumularPersonal(filas []pgsqlrepo.AtencionValorFila, r rangoFechas, local *string) map[string]*acumPersona {
	out := map[string]*acumPersona{}
	for _, a := range filas {
		if !enRango(a.Fecha, r) || (local != nil && !mismoLocal(a.LocalNombre, *local)) {
			continue
		}
		p := out[a.PersonaClave]
		if p == nil {
			p = &acumPersona{
				clave: a.PersonaClave, nombre: a.Nombre, empleadoID: a.EmpleadoID,
				dias: map[string]bool{}, clientes: map[string]bool{}, servicios: map[string]int{},
				nombresServicio: map[string]string{}, locales: map[string]bool{},
			}
			if a.Cargo != nil {
				p.cargo = *a.Cargo
			}
			out[a.PersonaClave] = p
		}
		p.atenciones++
		if a.Valor != nil {
			p.produccion += *a.Valor
		} else {
			p.sinValor++
		}
		if a.Minutos != nil {
			p.minutos += *a.Minutos
		}
		p.dias[soloFecha(a.Fecha).Format(fechaISO)] = true
		p.clientes[a.Cliente] = true
		p.locales[a.LocalNombre] = true
		// Toda atencion cuenta en el detalle por servicio, tambien las que no indican servicio.
		p.servicios[a.ServicioClave]++
		if p.nombresServicio[a.ServicioClave] == "" {
			p.nombresServicio[a.ServicioClave] = nombreServicio(a.ServicioClave, a.Servicio)
		}
	}
	return out
}

// nombreServicio es el nombre a mostrar de un servicio; las atenciones sin servicio se agrupan con un nombre propio.
func nombreServicio(clave, nombre string) string {
	if clave == "x" || strings.TrimSpace(nombre) == "" {
		return "Sin servicio indicado"
	}
	return nombre
}

// serviciosPersona lista todos los servicios que atendio una persona, del mas hecho al menos (sin agrupar ni recortar).
func serviciosPersona(p *acumPersona) []models.ServicioPersona {
	out := make([]models.ServicioPersona, 0, len(p.servicios))
	for clave, n := range p.servicios {
		out = append(out, models.ServicioPersona{
			Servicio: p.nombresServicio[clave], Atenciones: n, ParticipacionPct: pctSobre(float64(n), float64(p.atenciones)),
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Atenciones != out[j].Atenciones {
			return out[i].Atenciones > out[j].Atenciones
		}
		return strings.ToLower(out[i].Servicio) < strings.ToLower(out[j].Servicio)
	})
	return out
}

func mismoLocal(a, b string) bool {
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}

// costoLaboral es el costo para la empresa de un empleado en el rango: la planilla de sueldo de cada mes o, si no
// hay, el sueldo base mas el aporte patronal, prorrateado por los dias del rango dentro de cada mes.
func costoLaboral(d *pgsqlrepo.DatosReporte, empleadoID int, r rangoFechas, aportePatronalPct float64) (float64, bool) {
	var emp *pgsqlrepo.EmpleadoCostoFila
	for i := range d.Empleados {
		if d.Empleados[i].ID == empleadoID {
			emp = &d.Empleados[i]
		}
	}
	if emp == nil {
		return 0, false
	}
	planillas := map[string]float64{}
	for _, p := range d.Planillas {
		if p.EmpleadoID == empleadoID {
			planillas[inicioMes(p.Periodo).Format(fechaISO)] += p.CostoEmpresa
		}
	}
	total := 0.0
	for mes := inicioMes(r.desde); !mes.After(r.hasta); mes = mes.AddDate(0, 1, 0) {
		ini, fin := mes, finMes(mes)
		desde, hasta := r.desde, r.hasta
		if ini.After(desde) {
			desde = ini
		}
		if fin.Before(hasta) {
			hasta = fin
		}
		mensual, ok := planillas[mes.Format(fechaISO)]
		if !ok {
			trabajaba := !soloFecha(emp.FechaIngreso).After(fin) && (emp.FechaBaja == nil || !soloFecha(*emp.FechaBaja).Before(ini))
			if !trabajaba {
				continue
			}
			mensual = emp.SueldoBase
			if emp.AplicaAportes {
				mensual *= 1 + aportePatronalPct/100
			}
		}
		dias := float64(hasta.Sub(desde).Hours()/24) + 1
		total += mensual * dias / float64(fin.Day())
	}
	return redondearMonto(total), true
}

func pctSobre(parte, total float64) float64 {
	if total <= 0 {
		return 0
	}
	return redondear1(parte / total * 100)
}

func variacion(actual, anterior float64) *float64 {
	if math.Abs(anterior) < 0.005 {
		return nil
	}
	v := redondear1((actual - anterior) / math.Abs(anterior) * 100)
	return &v
}

func division(a, b float64) *float64 {
	if b <= 0 {
		return nil
	}
	v := math.Round(a/b*100) / 100
	return &v
}

// personalDe arma el resumen y el ranking (por atenciones) de un rango, comparado con anterior. pesoCosto reparte el
// costo de cada persona segun la parte de sus atenciones en el ambito (1 para todos los locales).
func personalDe(d *pgsqlrepo.DatosReporte, r, anterior rangoFechas, local *string, aportePct float64) (models.ResumenPersonal, []models.PersonaPeriodo) {
	actual := acumularPersonal(d.Atenciones, r, local)
	ant := acumularPersonal(d.Atenciones, anterior, local)
	var todos map[string]*acumPersona
	if local != nil {
		todos = acumularPersonal(d.Atenciones, r, nil)
	}
	res := models.ResumenPersonal{Personas: len(actual)}
	var costoConProduccion, produccionConCosto, minutos float64
	ranking := make([]models.PersonaPeriodo, 0, len(actual))
	for clave, p := range actual {
		fila := models.PersonaPeriodo{
			Clave: clave, Nombre: p.nombre, Cargo: p.cargo, Atenciones: p.atenciones,
			DiasTrabajados: len(p.dias), MinutosAtendidos: int(math.Round(p.minutos)), ClientesDistintos: len(p.clientes),
			Produccion: redondearMonto(p.produccion),
		}
		if a := ant[clave]; a != nil {
			fila.AtencionesAnterior, fila.ProduccionAnterior = a.atenciones, redondearMonto(a.produccion)
		}
		fila.VariacionAtencionesPct = variacion(float64(fila.Atenciones), float64(fila.AtencionesAnterior))
		fila.VariacionProduccionPct = variacion(fila.Produccion, fila.ProduccionAnterior)
		if fila.DiasTrabajados > 0 {
			fila.AtencionesPorDia = redondear1(float64(p.atenciones) / float64(fila.DiasTrabajados))
		}
		if p.atenciones > 0 {
			fila.ProduccionPorAtencion = redondearMonto(p.produccion / float64(p.atenciones))
		}
		locales := make([]string, 0, len(p.locales))
		for l := range p.locales {
			locales = append(locales, l)
		}
		sort.Strings(locales)
		fila.Locales = strings.Join(locales, ", ")
		topClave, topN := "", 0
		for k, n := range p.servicios {
			if k != "x" && (n > topN || (n == topN && k < topClave)) {
				topClave, topN = k, n
			}
		}
		fila.ServicioTop, fila.ServicioTopCantidad = p.nombresServicio[topClave], topN
		fila.Servicios = serviciosPersona(p)
		if p.empleadoID != nil {
			if costo, ok := costoLaboral(d, *p.empleadoID, r, aportePct); ok {
				if local != nil {
					if total := todos[clave]; total != nil && total.atenciones > 0 {
						costo = redondearMonto(costo * float64(p.atenciones) / float64(total.atenciones))
					}
				}
				fila.CostoLaboral = &costo
				fila.ProduccionSobreCosto = division(fila.Produccion, costo)
				costoConProduccion += costo
				produccionConCosto += fila.Produccion
			}
		}
		res.Atenciones += p.atenciones
		res.Produccion += p.produccion
		res.AtencionesSinValor += p.sinValor
		minutos += p.minutos
		ranking = append(ranking, fila)
	}
	for _, a := range ant {
		res.AtencionesAnterior += a.atenciones
		res.ProduccionAnterior += a.produccion
	}
	res.Produccion = redondearMonto(res.Produccion)
	res.ProduccionAnterior = redondearMonto(res.ProduccionAnterior)
	res.VariacionAtencionesPct = variacion(float64(res.Atenciones), float64(res.AtencionesAnterior))
	res.VariacionProduccionPct = variacion(res.Produccion, res.ProduccionAnterior)
	if res.Atenciones > 0 {
		res.ProduccionPorAtencion = redondearMonto(res.Produccion / float64(res.Atenciones))
	}
	if res.Personas > 0 {
		res.AtencionesPorPersona = redondear1(float64(res.Atenciones) / float64(res.Personas))
	}
	res.CostoLaboral = redondearMonto(costoConProduccion)
	res.ProduccionSobreCosto = division(produccionConCosto, costoConProduccion)
	res.MinutosAtendidos = int(math.Round(minutos))

	// El ranking va por atenciones: el precio de cada atencion varia (dosis, descuentos), la cantidad no.
	sort.SliceStable(ranking, func(i, j int) bool {
		x, y := ranking[i], ranking[j]
		if x.Atenciones != y.Atenciones {
			return x.Atenciones > y.Atenciones
		}
		return strings.ToLower(x.Nombre) < strings.ToLower(y.Nombre)
	})
	for i := range ranking {
		ranking[i].Posicion = i + 1
		ranking[i].ParticipacionPct = pctSobre(float64(ranking[i].Atenciones), float64(res.Atenciones))
	}
	return res, ranking
}

func serviciosDe(d *pgsqlrepo.DatosReporte, r, anterior rangoFechas) []models.ServicioPeriodo {
	type acum struct {
		nombre     string
		atenciones int
		produccion float64
		personas   map[string]int
		nombres    map[string]string
	}
	actual, ant := map[string]*acum{}, map[string]int{}
	total := 0
	for _, a := range d.Atenciones {
		if enRango(a.Fecha, anterior) {
			ant[a.ServicioClave]++
		}
		if !enRango(a.Fecha, r) {
			continue
		}
		x := actual[a.ServicioClave]
		if x == nil {
			x = &acum{nombre: nombreServicio(a.ServicioClave, a.Servicio), personas: map[string]int{}, nombres: map[string]string{}}
			actual[a.ServicioClave] = x
		}
		x.atenciones++
		total++
		if a.Valor != nil {
			x.produccion += *a.Valor
		}
		x.personas[a.PersonaClave]++
		x.nombres[a.PersonaClave] = a.Nombre
	}
	out := make([]models.ServicioPeriodo, 0, len(actual))
	for clave, x := range actual {
		top, topN := "", 0
		for k, n := range x.personas {
			if n > topN || (n == topN && k < top) {
				top, topN = k, n
			}
		}
		out = append(out, models.ServicioPeriodo{
			Servicio: x.nombre, Atenciones: x.atenciones, AtencionesAnterior: ant[clave],
			VariacionPct: variacion(float64(x.atenciones), float64(ant[clave])), Produccion: redondearMonto(x.produccion),
			ParticipacionPct: pctSobre(float64(x.atenciones), float64(total)), Personas: len(x.personas), TopNombre: x.nombres[top],
		})
	}
	// Del servicio mas realizado al menos: lo que se cobra por cada uno varia, las veces no.
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Atenciones != out[j].Atenciones {
			return out[i].Atenciones > out[j].Atenciones
		}
		return out[i].Servicio < out[j].Servicio
	})
	return out
}

// ── Clientes (agregado, sin nombres) ────────────────────────────────────────────

type clientesRango struct {
	activos                         map[int]bool
	nuevos, citas, canceladas, inas int
	ingresosConCliente              float64
	pagaron                         map[int]bool
}

func clientesDe(d *pgsqlrepo.DatosReporte, r rangoFechas, fl filtroLocal) clientesRango {
	c := clientesRango{activos: map[int]bool{}, pagaron: map[int]bool{}}
	for _, p := range d.Pagos {
		if enRango(p.Dia, r) && fl.acepta(p.LocalID) && p.ClienteID != nil {
			c.activos[*p.ClienteID] = true
			c.pagaron[*p.ClienteID] = true
			c.ingresosConCliente += p.Total
		}
	}
	for _, x := range d.Reservas {
		if !enRango(x.Fecha, r) || !fl.acepta(x.LocalID) {
			continue
		}
		switch x.Estado {
		case "COMPLETADO":
			c.citas++
			if x.ClienteID != nil {
				c.activos[*x.ClienteID] = true
			}
		case "CANCELADO":
			c.canceladas++
			if x.Motivo == "INASISTENCIA" {
				c.inas++
			}
		}
	}
	for id := range c.activos {
		if primera, ok := d.PrimeraActividad[id]; ok && enRango(primera, r) {
			c.nuevos++
		}
	}
	return c
}

func (c clientesRango) tasaCancelacion() float64 {
	return pctSobre(float64(c.canceladas), float64(c.citas+c.canceladas))
}

func (c clientesRango) ingresoPorCliente() float64 {
	if len(c.pagaron) == 0 {
		return 0
	}
	return redondearMonto(c.ingresosConCliente / float64(len(c.pagaron)))
}

// ── Indicadores con comparaciones ───────────────────────────────────────────────

type defIndicador struct {
	clave, nombre, unidad string
	mayorEsMejor          bool
}

// comparar arma un indicador con su valor actual y el de cada periodo comparado.
func comparar(def defIndicador, valor float64, claves []string, anteriores []float64) models.IndicadorPeriodo {
	ind := models.IndicadorPeriodo{
		Clave: def.clave, Nombre: def.nombre, Unidad: def.unidad, MayorEsMejor: def.mayorEsMejor,
		Valor: redondearMonto(valor), Comparaciones: make([]models.ValorComparado, 0, len(anteriores)),
	}
	for i, ant := range anteriores {
		vc := models.ValorComparado{Clave: claves[i], Valor: redondearMonto(ant), Diferencia: redondearMonto(valor - ant)}
		if def.unidad != "porcentaje" {
			vc.VariacionPct = variacion(valor, ant)
		}
		ind.Comparaciones = append(ind.Comparaciones, vc)
	}
	return ind
}

// foto son los numeros de un rango que se comparan.
type foto struct {
	fin      finanzasRango
	personal models.ResumenPersonal
	clientes clientesRango
}

func fotoDe(d *pgsqlrepo.DatosReporte, r rangoFechas, fl filtroLocal, local *string, aportePct float64) foto {
	personal, _ := personalDe(d, r, r, local, aportePct)
	return foto{fin: finanzasDe(d, r, fl), personal: personal, clientes: clientesDe(d, r, fl)}
}

type indicadorFoto struct {
	defIndicador
	valor func(f foto) float64
}

var (
	indIngresos   = defIndicador{"ingresos_total", "Ingresos totales", "moneda", true}
	indEgresos    = defIndicador{"egresos_total", "Egresos pagados", "moneda", false}
	indUtilidad   = defIndicador{"utilidad_neta", "Utilidad neta", "moneda", true}
	indMargen     = defIndicador{"margen_pct", "Margen neto", "porcentaje", true}
	indTicket     = defIndicador{"ticket_promedio", "Ticket promedio por cobro", "moneda", true}
	indCobros     = defIndicador{"cobros", "Cobros realizados", "cantidad", true}
	indAtenciones = defIndicador{"atenciones", "Atenciones", "cantidad", true}
	indAtenPers   = defIndicador{"atenciones_por_persona", "Atenciones por persona", "decimal", true}
	indClientes   = defIndicador{"clientes_atendidos", "Clientes atendidos", "cantidad", true}
	indNuevos     = defIndicador{"clientes_nuevos", "Clientes nuevos", "cantidad", true}
	indCancel     = defIndicador{"tasa_cancelacion_pct", "Tasa de cancelación", "porcentaje", false}
)

var indicadoresEjecutivos = []indicadorFoto{
	{indIngresos, func(f foto) float64 { return f.fin.ingresos() }},
	{indEgresos, func(f foto) float64 { return f.fin.egresos() }},
	{indUtilidad, func(f foto) float64 { return f.fin.utilidad() }},
	{indMargen, func(f foto) float64 { return f.fin.margen() }},
	{indTicket, func(f foto) float64 { return f.fin.ticket() }},
	{indCobros, func(f foto) float64 { return float64(f.fin.pagos) }},
	{indAtenciones, func(f foto) float64 { return float64(f.personal.Atenciones) }},
	{indAtenPers, func(f foto) float64 { return f.personal.AtencionesPorPersona }},
	{indClientes, func(f foto) float64 { return float64(len(f.clientes.activos)) }},
	{indNuevos, func(f foto) float64 { return float64(f.clientes.nuevos) }},
	{indCancel, func(f foto) float64 { return f.clientes.tasaCancelacion() }},
}

// indicadoresLocal: ingresos, egresos, utilidad, margen (las posiciones 0 a 3 se leen por indice), ticket, atenciones y clientes.
var indicadoresLocal = []indicadorFoto{
	indicadoresEjecutivos[0], indicadoresEjecutivos[1], indicadoresEjecutivos[2], indicadoresEjecutivos[3],
	indicadoresEjecutivos[4], indicadoresEjecutivos[6], indicadoresEjecutivos[8],
}

var indicadoresClientes = []indicadorFoto{
	{indClientes, func(f foto) float64 { return float64(len(f.clientes.activos)) }},
	{indNuevos, func(f foto) float64 { return float64(f.clientes.nuevos) }},
	{defIndicador{"clientes_recurrentes", "Clientes recurrentes", "cantidad", true},
		func(f foto) float64 { return float64(len(f.clientes.activos) - f.clientes.nuevos) }},
	{defIndicador{"ingreso_por_cliente", "Ingreso por cliente que pagó", "moneda", true},
		func(f foto) float64 { return f.clientes.ingresoPorCliente() }},
	{defIndicador{"citas_completadas", "Citas completadas", "cantidad", true},
		func(f foto) float64 { return float64(f.clientes.citas) }},
	{defIndicador{"citas_canceladas", "Citas canceladas", "cantidad", false},
		func(f foto) float64 { return float64(f.clientes.canceladas) }},
	{defIndicador{"inasistencias", "Inasistencias", "cantidad", false},
		func(f foto) float64 { return float64(f.clientes.inas) }},
	{indCancel, func(f foto) float64 { return f.clientes.tasaCancelacion() }},
}

func indicadoresDe(defs []indicadorFoto, actual foto, comparadas []foto, claves []string) []models.IndicadorPeriodo {
	out := make([]models.IndicadorPeriodo, 0, len(defs))
	for _, def := range defs {
		anteriores := make([]float64, len(comparadas))
		for i, f := range comparadas {
			anteriores[i] = def.valor(f)
		}
		out = append(out, comparar(def.defIndicador, def.valor(actual), claves, anteriores))
	}
	return out
}

// ── Armado ──────────────────────────────────────────────────────────────────────

func armarReporte(plan planReporte, d *pgsqlrepo.DatosReporte, cfg ConfigTrastienda, ahora time.Time) *models.ReportePeriodico {
	moneda := cfg.Moneda
	if moneda == "" {
		moneda = "Bs"
	}
	aporte := cfg.AportePatronalPct
	principal := plan.comparaciones[0]
	rep := &models.ReportePeriodico{
		Version: VersionReportePeriodico, Tipo: plan.tipo, Titulo: plan.titulo,
		Desde: plan.actual.desde.Format(fechaISO), Hasta: plan.actual.hasta.Format(fechaISO),
		GeneradoEn: ahora.Format(time.RFC3339), ZonaHoraria: cfg.ZonaHoraria, Moneda: moneda,
	}
	todos := filtroLocal{}
	actual := fotoDe(d, plan.actual, todos, nil, aporte)
	claves := []string{}
	comparadas := []foto{}
	for _, c := range plan.comparaciones {
		claves = append(claves, c.clave)
		comparadas = append(comparadas, fotoDe(d, c.rangoFechas, todos, nil, aporte))
		rep.Comparaciones = append(rep.Comparaciones, models.PeriodoComparado{
			Clave: c.clave, Etiqueta: c.etiqueta, Desde: c.desde.Format(fechaISO), Hasta: c.hasta.Format(fechaISO),
		})
	}

	rep.Indicadores = indicadoresDe(indicadoresEjecutivos, actual, comparadas, claves)
	rep.EstadoResultados = estadoResultados(actual.fin, comparadas, claves)
	rep.Ingresos = mezclaIngresos(d, plan.actual, principal.rangoFechas)
	rep.Egresos = egresosCategorias(d, plan.actual, principal.rangoFechas, actual.fin.ingresos())
	if plan.tipo == ReporteMensual {
		rep.PuntoEquilibrio = puntoEquilibrio(actual.fin)
	} else {
		rep.MesEnCurso = mesEnCurso(d, plan.actual.hasta)
	}

	rep.Tendencia = models.TendenciaPeriodo{Titulo: plan.tituloTendencia, Filas: []models.FilaTendencia{}}
	for _, fila := range plan.tendencia {
		f := finanzasDe(d, fila.rangoFechas, todos)
		ft := models.FilaTendencia{
			Etiqueta: fila.etiqueta, Desde: fila.desde.Format(fechaISO), Hasta: fila.hasta.Format(fechaISO),
			EsActual: fila.esActual, Ingresos: redondearMonto(f.ingresos()), Egresos: redondearMonto(f.egresos()),
			Utilidad: redondearMonto(f.utilidad()), TicketPromedio: f.ticket(),
		}
		if f.ingresos() > 0 {
			m := f.margen()
			ft.MargenPct = &m
		}
		for _, a := range d.Atenciones {
			if enRango(a.Fecha, fila.rangoFechas) {
				ft.Atenciones++
			}
		}
		rep.Tendencia.Filas = append(rep.Tendencia.Filas, ft)
	}

	resumen, ranking := personalDe(d, plan.actual, principal.rangoFechas, nil, aporte)
	rep.Personal = models.PersonalPeriodo{Resumen: resumen, Ranking: ranking, Locales: []models.PersonalLocal{}}
	for _, nombre := range localesConAtenciones(d, plan.actual) {
		n := nombre
		res, rk := personalDe(d, plan.actual, principal.rangoFechas, &n, aporte)
		rep.Personal.Locales = append(rep.Personal.Locales, models.PersonalLocal{Local: nombre, Resumen: res, Ranking: rk})
	}
	rep.Servicios = serviciosDe(d, plan.actual, principal.rangoFechas)
	rep.Locales = localesDe(d, plan, claves, aporte)

	rep.Clientes = models.ClientesPeriodo{
		Indicadores: indicadoresDe(indicadoresClientes, actual, comparadas, claves),
		PorCobrar:   redondearMonto(d.PorCobrar), ClientesConDeuda: d.ClientesDeben, SaldoAFavor: redondearMonto(d.SaldoAFavor),
	}
	insumos := costoInsumos(d, plan.actual, todos)
	rep.Inventario = models.InventarioPeriodo{
		ValorStock: redondearMonto(d.ValorStock), ItemsBajoStock: d.ItemsBajoStock, CostoInsumos: redondearMonto(insumos),
	}
	if actual.fin.ingresos() > 0 {
		v := pctSobre(insumos, actual.fin.ingresos())
		rep.Inventario.CostoInsumosPctIngresos = &v
	}

	rep.Hallazgos = hallazgos(rep, actual, principal, moneda, gastosGenerales(d, plan.actual), actual.fin.pendientes)
	rep.Notas = notasReporte(rep, principal)
	return rep
}

func estadoResultados(f finanzasRango, comparadas []foto, claves []string) []models.LineaResultado {
	lineas := []struct {
		def   defIndicador
		nivel int
		valor func(f finanzasRango) float64
	}{
		{defIndicador{"ingresos_ventas", "Ventas y cobros", "moneda", true}, 0, func(f finanzasRango) float64 { return f.ventas }},
		{defIndicador{"ingresos_otros", "Otros ingresos", "moneda", true}, 0, func(f finanzasRango) float64 { return f.otros }},
		{indIngresos, 1, finanzasRango.ingresos},
		{defIndicador{"egresos_fijos", "Egresos fijos", "moneda", false}, 0, func(f finanzasRango) float64 { return f.fijos }},
		{defIndicador{"egresos_variables", "Egresos variables", "moneda", false}, 0, func(f finanzasRango) float64 { return f.variables }},
		{indEgresos, 1, finanzasRango.egresos},
		{indUtilidad, 2, finanzasRango.utilidad},
		{indMargen, 2, finanzasRango.margen},
	}
	out := make([]models.LineaResultado, 0, len(lineas))
	for _, l := range lineas {
		anteriores := make([]float64, len(comparadas))
		for i, c := range comparadas {
			anteriores[i] = l.valor(c.fin)
		}
		lr := models.LineaResultado{IndicadorPeriodo: comparar(l.def, l.valor(f), claves, anteriores), Nivel: l.nivel}
		if l.def.unidad == "moneda" && f.ingresos() > 0 {
			v := pctSobre(l.valor(f), f.ingresos())
			lr.PctIngresos = &v
		}
		out = append(out, lr)
	}
	return out
}

var nombresMetodo = map[string]string{
	"efectivo": "Efectivo", "tarjeta": "Tarjeta", "qr": "QR", "transferencia": "Transferencia", "sin_tipo": "Sin método",
}

func mezclaIngresos(d *pgsqlrepo.DatosReporte, r, anterior rangoFechas) models.MezclaIngresos {
	out := models.MezclaIngresos{PorLinea: []models.Participacion{}, PorMetodo: []models.Participacion{}}
	montos, cantidades := mezclaPorLinea(d, r)
	montosAnt, _ := mezclaPorLinea(d, anterior)
	total := 0.0
	for _, v := range montos {
		total += v
	}
	for _, l := range lineasNegocio {
		if math.Abs(montos[l.clave]) < 0.005 && math.Abs(montosAnt[l.clave]) < 0.005 {
			continue
		}
		out.PorLinea = append(out.PorLinea, models.Participacion{
			Clave: l.clave, Nombre: l.nombre, Valor: redondearMonto(montos[l.clave]), ParticipacionPct: pctSobre(montos[l.clave], total),
			Anterior: redondearMonto(montosAnt[l.clave]), VariacionPct: variacion(montos[l.clave], montosAnt[l.clave]),
			Cantidad: cantidades[l.clave],
		})
	}
	sort.SliceStable(out.PorLinea, func(i, j int) bool { return out.PorLinea[i].Valor > out.PorLinea[j].Valor })

	metodos, cantMetodos := porMetodo(d, r)
	metodosAnt, _ := porMetodo(d, anterior)
	claves := map[string]bool{}
	for k := range metodos {
		claves[k] = true
	}
	for k := range metodosAnt {
		claves[k] = true
	}
	totalMetodos := 0.0
	for _, v := range metodos {
		totalMetodos += v
	}
	for k := range claves {
		nombre := nombresMetodo[k]
		if nombre == "" {
			nombre = k
		}
		out.PorMetodo = append(out.PorMetodo, models.Participacion{
			Clave: k, Nombre: nombre, Valor: redondearMonto(metodos[k]), ParticipacionPct: pctSobre(metodos[k], totalMetodos),
			Anterior: redondearMonto(metodosAnt[k]), VariacionPct: variacion(metodos[k], metodosAnt[k]), Cantidad: cantMetodos[k],
		})
	}
	sort.SliceStable(out.PorMetodo, func(i, j int) bool {
		if out.PorMetodo[i].Valor != out.PorMetodo[j].Valor {
			return out.PorMetodo[i].Valor > out.PorMetodo[j].Valor
		}
		return out.PorMetodo[i].Clave < out.PorMetodo[j].Clave
	})
	return out
}

func egresosCategorias(d *pgsqlrepo.DatosReporte, r, anterior rangoFechas, ingresos float64) []models.CategoriaEgreso {
	actual, ant := egresosPorCategoria(d, r), egresosPorCategoria(d, anterior)
	total := 0.0
	for _, v := range actual {
		total += v
	}
	claves := map[claveCategoria]bool{}
	for k := range actual {
		claves[k] = true
	}
	for k := range ant {
		claves[k] = true
	}
	out := []models.CategoriaEgreso{}
	for k := range claves {
		c := models.CategoriaEgreso{
			Categoria: k.categoria, Clase: k.clase, Valor: redondearMonto(actual[k]), PctEgresos: pctSobre(actual[k], total),
			Anterior: redondearMonto(ant[k]), VariacionPct: variacion(actual[k], ant[k]),
		}
		if ingresos > 0 {
			v := pctSobre(actual[k], ingresos)
			c.PctIngresos = &v
		}
		out = append(out, c)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Valor != out[j].Valor {
			return out[i].Valor > out[j].Valor
		}
		if out[i].Anterior != out[j].Anterior {
			return out[i].Anterior > out[j].Anterior
		}
		return out[i].Categoria < out[j].Categoria
	})
	return out
}

func mesEnCurso(d *pgsqlrepo.DatosReporte, corte time.Time) *models.MesEnCurso {
	ini := inicioMes(corte)
	diasMes := finMes(corte).Day()
	transcurridos := corte.Day()
	mes := finanzasDe(d, rangoFechas{ini, corte}, filtroLocal{})
	antIni := inicioMes(ini.AddDate(0, 0, -1))
	antFin := finMes(antIni)
	antCorte := antIni.AddDate(0, 0, transcurridos-1)
	if antCorte.After(antFin) {
		antCorte = antFin
	}
	completo := finanzasDe(d, rangoFechas{antIni, antFin}, filtroLocal{})
	alCorte := finanzasDe(d, rangoFechas{antIni, antCorte}, filtroLocal{})
	promedio := mes.ingresos() / float64(transcurridos)
	proyeccion := promedio * float64(diasMes)
	return &models.MesEnCurso{
		Mes: ini.Format("2006-01"), Corte: corte.Format(fechaISO), DiasTranscurridos: transcurridos, DiasDelMes: diasMes,
		Ingresos: redondearMonto(mes.ingresos()), Egresos: redondearMonto(mes.egresos()), Utilidad: redondearMonto(mes.utilidad()),
		PromedioDiario: redondearMonto(promedio), ProyeccionIngresos: redondearMonto(proyeccion),
		MesAnteriorIngresos: redondearMonto(completo.ingresos()), MesAnteriorAlCorte: redondearMonto(alCorte.ingresos()),
		VariacionAlCortePct:        variacion(mes.ingresos(), alCorte.ingresos()),
		ProyeccionVsMesAnteriorPct: variacion(proyeccion, completo.ingresos()),
	}
}

func puntoEquilibrio(f finanzasRango) *models.PuntoEquilibrio {
	pe := &models.PuntoEquilibrio{EgresosFijos: redondearMonto(f.fijos), EgresosVariables: redondearMonto(f.variables)}
	if f.ingresos() <= 0 {
		return pe
	}
	mc := (f.ingresos() - f.variables) / f.ingresos()
	pe.MargenContribucionPct = redondear1(mc * 100)
	if mc <= 0 {
		return pe
	}
	eq := redondearMonto(f.fijos / mc)
	pe.IngresosEquilibrio = &eq
	holgura := redondearMonto(f.ingresos() - eq)
	pe.Holgura = &holgura
	if eq > 0 {
		a := redondear1(f.ingresos() / eq * 100)
		pe.AlcanzadoPct = &a
	}
	return pe
}

func localesConAtenciones(d *pgsqlrepo.DatosReporte, r rangoFechas) []string {
	vistos := map[string]bool{}
	out := []string{}
	for _, a := range d.Atenciones {
		k := strings.ToUpper(strings.TrimSpace(a.LocalNombre))
		if enRango(a.Fecha, r) && !vistos[k] {
			vistos[k] = true
			out = append(out, a.LocalNombre)
		}
	}
	sort.Strings(out)
	return out
}

func localesDe(d *pgsqlrepo.DatosReporte, plan planReporte, claves []string, aporte float64) []models.LocalPeriodo {
	nombres := map[int]string{}
	for _, l := range d.Locales {
		nombres[l.ID] = l.Nombre
	}
	// Todos los locales con algo en el periodo o en lo comparado, activos o no.
	ids := map[int]bool{}
	marcar := func(id *int, fecha time.Time) {
		if id == nil {
			return
		}
		if enRango(fecha, plan.actual) {
			ids[*id] = true
		}
		for _, c := range plan.comparaciones {
			if enRango(fecha, c.rangoFechas) {
				ids[*id] = true
			}
		}
	}
	for _, p := range d.Pagos {
		marcar(p.LocalID, p.Dia)
	}
	for _, m := range d.Movimientos {
		marcar(m.LocalID, m.Fecha)
	}
	for _, a := range d.Atenciones {
		marcar(a.LocalID, a.Fecha)
	}
	ingresosLocales := 0.0
	out := []models.LocalPeriodo{}
	for id := range ids {
		localID := id
		nombre := nombres[id]
		if nombre == "" {
			nombre = fmt.Sprintf("Local %d", id)
			for _, a := range d.Atenciones {
				if a.LocalID != nil && *a.LocalID == id {
					nombre = a.LocalNombre
					break
				}
			}
		}
		fl := filtroLocal{&localID}
		actual := fotoDe(d, plan.actual, fl, &nombre, aporte)
		comparadas := []foto{}
		for _, c := range plan.comparaciones {
			comparadas = append(comparadas, fotoDe(d, c.rangoFechas, fl, &nombre, aporte))
		}
		ingresosLocales += actual.fin.ingresos()
		out = append(out, models.LocalPeriodo{Local: nombre, Indicadores: indicadoresDe(indicadoresLocal, actual, comparadas, claves)})
	}
	for i := range out {
		out[i].ParticipacionIngresosPct = pctSobre(out[i].Indicadores[0].Valor, ingresosLocales)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Indicadores[0].Valor != out[j].Indicadores[0].Valor {
			return out[i].Indicadores[0].Valor > out[j].Indicadores[0].Valor
		}
		return out[i].Local < out[j].Local
	})
	return out
}
