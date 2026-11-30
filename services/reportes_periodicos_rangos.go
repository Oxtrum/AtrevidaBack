package services

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// Tipos de reporte periodico.
const (
	ReporteDiario  = "diario"
	ReporteSemanal = "semanal"
	ReporteMensual = "mensual"
)

// TiposReportePeriodico es el orden en que se generan y envian.
var TiposReportePeriodico = []string{ReporteDiario, ReporteSemanal, ReporteMensual}

var diasCortos = [...]string{"dom", "lun", "mar", "mié", "jue", "vie", "sáb"}
var diasLargos = [...]string{"domingo", "lunes", "martes", "miércoles", "jueves", "viernes", "sábado"}
var mesesLargos = [...]string{"enero", "febrero", "marzo", "abril", "mayo", "junio", "julio", "agosto", "septiembre",
	"octubre", "noviembre", "diciembre"}
var mesesCortos = [...]string{"ene", "feb", "mar", "abr", "may", "jun", "jul", "ago", "sep", "oct", "nov", "dic"}

// rangoComparado es un periodo contra el que se compara el reporte.
type rangoComparado struct {
	clave, etiqueta string
	rangoFechas
}

// filaTendenciaPlan es una fila de la tendencia: un dia, una semana o un mes.
type filaTendenciaPlan struct {
	etiqueta string
	rangoFechas
	esActual bool
}

// planReporte dice que cubre un reporte: su periodo, contra que se compara y que filas lleva la tendencia.
type planReporte struct {
	tipo   string
	titulo string
	actual rangoFechas
	// comparaciones[0] es la principal: contra ella se comparan el personal, los servicios y los clientes.
	comparaciones   []rangoComparado
	tituloTendencia string
	tendencia       []filaTendenciaPlan
}

func soloFecha(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

func inicioMes(t time.Time) time.Time { return time.Date(t.Year(), t.Month(), 1, 0, 0, 0, 0, time.UTC) }

func finMes(t time.Time) time.Time { return time.Date(t.Year(), t.Month()+1, 0, 0, 0, 0, 0, time.UTC) }

// lunesDe devuelve el lunes de la semana (lunes a domingo) que contiene a t.
func lunesDe(t time.Time) time.Time { return soloFecha(t).AddDate(0, 0, -((int(t.Weekday()) + 6) % 7)) }

func ddmm(t time.Time) string { return fmt.Sprintf("%02d/%02d", t.Day(), int(t.Month())) }

// fechaLarga: "domingo 29 de noviembre de 2026".
func fechaLarga(t time.Time) string {
	return fmt.Sprintf("%s %d de %s de %d", diasLargos[t.Weekday()], t.Day(), mesesLargos[t.Month()-1], t.Year())
}

// NormalizarTipoReporte valida el tipo de reporte.
func NormalizarTipoReporte(tipo string) (string, error) {
	t := strings.ToLower(strings.TrimSpace(tipo))
	for _, valido := range TiposReportePeriodico {
		if t == valido {
			return t, nil
		}
	}
	return "", errors.New("tipo invalido, valores permitidos: diario, semanal, mensual")
}

// planificarReporte arma el plan del reporte del tipo dado que contiene a fecha.
//   - Diario: el dia; se compara con el dia anterior y con el mismo dia de la semana pasada. Tendencia: 7 dias.
//   - Semanal: lunes a domingo; se compara con la semana anterior. Tendencia: las semanas del mes hasta esta.
//   - Mensual: el mes calendario; se compara con el mes anterior y con el mismo mes del anio pasado. Tendencia: 6 meses.
func planificarReporte(tipo string, fecha time.Time) (planReporte, error) {
	f := soloFecha(fecha)
	p := planReporte{tipo: tipo}
	switch tipo {
	case ReporteDiario:
		p.actual = rangoFechas{f, f}
		p.titulo = "Reporte diario del " + fechaLarga(f)
		ayer := f.AddDate(0, 0, -1)
		semana := f.AddDate(0, 0, -7)
		p.comparaciones = []rangoComparado{
			{"anterior", "Día anterior (" + diasCortos[ayer.Weekday()] + " " + ddmm(ayer) + ")", rangoFechas{ayer, ayer}},
			{"semana_pasada", "Mismo día de la semana pasada (" + diasCortos[semana.Weekday()] + " " + ddmm(semana) + ")", rangoFechas{semana, semana}},
		}
		p.tituloTendencia = "Últimos 7 días"
		for i := 6; i >= 0; i-- {
			d := f.AddDate(0, 0, -i)
			p.tendencia = append(p.tendencia, filaTendenciaPlan{diasCortos[d.Weekday()] + " " + ddmm(d), rangoFechas{d, d}, i == 0})
		}
	case ReporteSemanal:
		lunes := lunesDe(f)
		domingo := lunes.AddDate(0, 0, 6)
		p.actual = rangoFechas{lunes, domingo}
		p.titulo = fmt.Sprintf("Reporte semanal del %s al %s", ddmm(lunes), ddmm(domingo)+fmt.Sprintf("/%d", domingo.Year()))
		p.comparaciones = []rangoComparado{
			{"anterior", "Semana anterior (" + ddmm(lunes.AddDate(0, 0, -7)) + " al " + ddmm(domingo.AddDate(0, 0, -7)) + ")",
				rangoFechas{lunes.AddDate(0, 0, -7), domingo.AddDate(0, 0, -7)}},
		}
		// Semanas del mes al que pertenece el domingo, recortadas al mes, desde el dia 1 hasta esta semana.
		mesIni, mesFin := inicioMes(domingo), finMes(domingo)
		p.tituloTendencia = "Semanas de " + mesesLargos[domingo.Month()-1] + fmt.Sprintf(" %d", domingo.Year())
		n := 1
		for ini := mesIni; !ini.After(domingo); n++ {
			fin := lunesDe(ini).AddDate(0, 0, 6)
			if fin.After(mesFin) {
				fin = mesFin
			}
			p.tendencia = append(p.tendencia, filaTendenciaPlan{
				fmt.Sprintf("S%d %s-%s", n, ddmm(ini), ddmm(fin)), rangoFechas{ini, fin}, !fin.Before(domingo),
			})
			ini = fin.AddDate(0, 0, 1)
		}
	case ReporteMensual:
		ini, fin := inicioMes(f), finMes(f)
		p.actual = rangoFechas{ini, fin}
		p.titulo = fmt.Sprintf("Reporte mensual de %s %d", mesesLargos[ini.Month()-1], ini.Year())
		antFin := ini.AddDate(0, 0, -1)
		antIni := inicioMes(antFin)
		anioIni := ini.AddDate(-1, 0, 0)
		p.comparaciones = []rangoComparado{
			{"anterior", fmt.Sprintf("Mes anterior (%s %d)", mesesLargos[antIni.Month()-1], antIni.Year()), rangoFechas{antIni, antFin}},
			{"anio_pasado", fmt.Sprintf("Mismo mes del año pasado (%s %d)", mesesLargos[anioIni.Month()-1], anioIni.Year()),
				rangoFechas{anioIni, finMes(anioIni)}},
		}
		p.tituloTendencia = "Últimos 6 meses"
		for i := 5; i >= 0; i-- {
			m := ini.AddDate(0, -i, 0)
			p.tendencia = append(p.tendencia, filaTendenciaPlan{
				fmt.Sprintf("%s %d", mesesCortos[m.Month()-1], m.Year()), rangoFechas{m, finMes(m)}, i == 0,
			})
		}
	default:
		return p, errors.New("tipo invalido, valores permitidos: diario, semanal, mensual")
	}
	return p, nil
}

// reportesQueTocan dice que reportes se envian la noche del dia dado: el diario siempre, el semanal los domingos y
// el mensual el ultimo dia del mes.
func reportesQueTocan(hoy time.Time) []string {
	f := soloFecha(hoy)
	tipos := []string{ReporteDiario}
	if f.Weekday() == time.Sunday {
		tipos = append(tipos, ReporteSemanal)
	}
	if f.AddDate(0, 0, 1).Month() != f.Month() {
		tipos = append(tipos, ReporteMensual)
	}
	return tipos
}
