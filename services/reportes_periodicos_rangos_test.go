package services

import (
	"reflect"
	"testing"
)

func rango(r rangoFechas) [2]string {
	return [2]string{r.desde.Format(fechaISO), r.hasta.Format(fechaISO)}
}

func TestReportesQueTocanCadaNoche(t *testing.T) {
	casos := []struct {
		fecha string
		tipos []string
	}{
		{"2026-11-25", []string{ReporteDiario}},                                 // miercoles
		{"2026-11-29", []string{ReporteDiario, ReporteSemanal}},                 // domingo
		{"2026-11-30", []string{ReporteDiario, ReporteMensual}},                 // lunes, fin de mes
		{"2026-05-31", []string{ReporteDiario, ReporteSemanal, ReporteMensual}}, // domingo y fin de mes
		{"2028-02-28", []string{ReporteDiario}},                                 // bisiesto: aun no es fin de mes
		{"2028-02-29", []string{ReporteDiario, ReporteMensual}},                 // martes, fin de febrero bisiesto
		{"2027-02-28", []string{ReporteDiario, ReporteSemanal, ReporteMensual}}, // domingo, fin de febrero
	}
	for _, c := range casos {
		got := reportesQueTocan(dia(c.fecha))
		if !reflect.DeepEqual(got, c.tipos) {
			t.Errorf("%s: tipos = %v, quiero %v", c.fecha, got, c.tipos)
		}
	}
}

func TestPlanDiarioComparaConAyerYConElMismoDiaDeLaSemanaPasada(t *testing.T) {
	p, err := planificarReporte(ReporteDiario, dia("2026-11-29"))
	if err != nil {
		t.Fatal(err)
	}
	if rango(p.actual) != [2]string{"2026-11-29", "2026-11-29"} {
		t.Fatalf("actual = %v", rango(p.actual))
	}
	if len(p.comparaciones) != 2 || p.comparaciones[0].clave != "anterior" ||
		rango(p.comparaciones[0].rangoFechas) != [2]string{"2026-11-28", "2026-11-28"} ||
		rango(p.comparaciones[1].rangoFechas) != [2]string{"2026-11-22", "2026-11-22"} {
		t.Fatalf("comparaciones = %+v", p.comparaciones)
	}
	if len(p.tendencia) != 7 || rango(p.tendencia[0].rangoFechas)[0] != "2026-11-23" || !p.tendencia[6].esActual || p.tendencia[5].esActual {
		t.Fatalf("tendencia = %+v", p.tendencia)
	}
	if p.titulo != "Reporte diario del domingo 29 de noviembre de 2026" {
		t.Fatalf("titulo = %q", p.titulo)
	}
}

func TestPlanSemanalVaDeLunesADomingoYListaLasSemanasDelMes(t *testing.T) {
	// Cualquier dia de la semana da la misma semana.
	for _, f := range []string{"2026-11-23", "2026-11-26", "2026-11-29"} {
		p, err := planificarReporte(ReporteSemanal, dia(f))
		if err != nil {
			t.Fatal(err)
		}
		if rango(p.actual) != [2]string{"2026-11-23", "2026-11-29"} {
			t.Fatalf("%s: actual = %v", f, rango(p.actual))
		}
		if rango(p.comparaciones[0].rangoFechas) != [2]string{"2026-11-16", "2026-11-22"} {
			t.Fatalf("%s: anterior = %v", f, rango(p.comparaciones[0].rangoFechas))
		}
		// Noviembre 2026 empieza en domingo: S1 es solo el dia 1.
		quiero := [][2]string{
			{"2026-11-01", "2026-11-01"}, {"2026-11-02", "2026-11-08"}, {"2026-11-09", "2026-11-15"},
			{"2026-11-16", "2026-11-22"}, {"2026-11-23", "2026-11-29"},
		}
		if len(p.tendencia) != len(quiero) {
			t.Fatalf("%s: semanas = %+v", f, p.tendencia)
		}
		for i, q := range quiero {
			if rango(p.tendencia[i].rangoFechas) != q || p.tendencia[i].esActual != (i == len(quiero)-1) {
				t.Fatalf("%s: semana %d = %v actual=%v", f, i, rango(p.tendencia[i].rangoFechas), p.tendencia[i].esActual)
			}
		}
		if p.tendencia[0].etiqueta != "S1 01/11-01/11" {
			t.Fatalf("etiqueta = %q", p.tendencia[0].etiqueta)
		}
	}
}

func TestPlanSemanalQueCruzaDeMesUsaElMesDelDomingo(t *testing.T) {
	// Semana del lunes 28 de septiembre al domingo 4 de octubre de 2026.
	p, err := planificarReporte(ReporteSemanal, dia("2026-09-30"))
	if err != nil {
		t.Fatal(err)
	}
	if rango(p.actual) != [2]string{"2026-09-28", "2026-10-04"} {
		t.Fatalf("actual = %v", rango(p.actual))
	}
	if len(p.tendencia) != 1 || rango(p.tendencia[0].rangoFechas) != [2]string{"2026-10-01", "2026-10-04"} || !p.tendencia[0].esActual {
		t.Fatalf("tendencia = %+v", p.tendencia)
	}
}

func TestPlanMensualComparaConElMesAnteriorYElDelAnioPasado(t *testing.T) {
	p, err := planificarReporte(ReporteMensual, dia("2026-03-15"))
	if err != nil {
		t.Fatal(err)
	}
	if rango(p.actual) != [2]string{"2026-03-01", "2026-03-31"} {
		t.Fatalf("actual = %v", rango(p.actual))
	}
	if rango(p.comparaciones[0].rangoFechas) != [2]string{"2026-02-01", "2026-02-28"} ||
		rango(p.comparaciones[1].rangoFechas) != [2]string{"2025-03-01", "2025-03-31"} {
		t.Fatalf("comparaciones = %+v", p.comparaciones)
	}
	if len(p.tendencia) != 6 || rango(p.tendencia[0].rangoFechas) != [2]string{"2025-10-01", "2025-10-31"} ||
		p.tendencia[5].etiqueta != "mar 2026" || !p.tendencia[5].esActual {
		t.Fatalf("tendencia = %+v", p.tendencia)
	}
}

func TestNormalizarTipoReporte(t *testing.T) {
	if tipo, err := NormalizarTipoReporte(" Semanal "); err != nil || tipo != ReporteSemanal {
		t.Fatalf("tipo=%q err=%v", tipo, err)
	}
	if _, err := NormalizarTipoReporte("quincenal"); err == nil {
		t.Fatal("quincenal no es un tipo de reporte periodico")
	}
}
