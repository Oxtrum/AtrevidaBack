package services

import (
	"fmt"
	"math"
	"strings"

	"atrevida-agenda-api/models"
)

// Hallazgos del reporte: frases cortas con lo que un gerente necesita saber primero. Son reglas fijas sobre los
// numeros del reporte (no hay texto inventado): si un dato no alcanza para concluir algo, la frase no se agrega.

// milesTexto separa los miles con punto: 12.345.
func milesTexto(n int64) string {
	neg := n < 0
	if neg {
		n = -n
	}
	s := fmt.Sprintf("%d", n)
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte('.')
		}
		b.WriteRune(c)
	}
	if neg {
		return "-" + b.String()
	}
	return b.String()
}

// dineroTexto: Bs 1.234,50.
func dineroTexto(moneda string, v float64) string {
	c := int64(math.Round(math.Abs(v) * 100))
	s := fmt.Sprintf("%s %s,%02d", moneda, milesTexto(c/100), c%100)
	if v < 0 {
		return "-" + s
	}
	return s
}

// pctTexto: 12,5 %.
func pctTexto(v float64) string {
	return strings.Replace(fmt.Sprintf("%.1f %%", v), ".", ",", 1)
}

func pctAbs(v float64) string { return pctTexto(math.Abs(v)) }

func indicadorPorClave(inds []models.IndicadorPeriodo, clave string) (models.IndicadorPeriodo, bool) {
	for _, i := range inds {
		if i.Clave == clave {
			return i, true
		}
	}
	return models.IndicadorPeriodo{}, false
}

func hallazgos(rep *models.ReportePeriodico, actual foto, principal rangoComparado, moneda string, generales, pendientes float64) []models.Hallazgo {
	out := []models.Hallazgo{}
	agregar := func(tipo, texto string) { out = append(out, models.Hallazgo{Tipo: tipo, Texto: texto}) }
	contra := frenteA(principal.etiqueta)
	ing := actual.fin.ingresos()

	// 1. Resultado del periodo.
	if utilidad := actual.fin.utilidad(); utilidad < -0.005 {
		agregar("alerta", fmt.Sprintf("El periodo cerró con pérdida de %s: los egresos (%s) superaron a los ingresos (%s).",
			dineroTexto(moneda, -utilidad), dineroTexto(moneda, actual.fin.egresos()), dineroTexto(moneda, ing)))
	}

	// 2. Ingresos frente a la comparacion principal.
	if ind, ok := indicadorPorClave(rep.Indicadores, "ingresos_total"); ok && len(ind.Comparaciones) > 0 {
		c := ind.Comparaciones[0]
		switch {
		case c.VariacionPct != nil && *c.VariacionPct >= 0.05:
			agregar("positivo", fmt.Sprintf("Los ingresos subieron %s frente %s: %s contra %s.",
				pctAbs(*c.VariacionPct), contra, dineroTexto(moneda, ind.Valor), dineroTexto(moneda, c.Valor)))
		case c.VariacionPct != nil && *c.VariacionPct <= -0.05:
			agregar("negativo", fmt.Sprintf("Los ingresos bajaron %s frente %s: %s contra %s.",
				pctAbs(*c.VariacionPct), contra, dineroTexto(moneda, ind.Valor), dineroTexto(moneda, c.Valor)))
		case c.VariacionPct == nil && ind.Valor > 0:
			agregar("info", fmt.Sprintf("Ingresos de %s; en %s no hubo ingresos para comparar.", dineroTexto(moneda, ind.Valor), contra))
		case ind.Valor == 0:
			agregar("alerta", "No se registraron ingresos en el periodo.")
		}
	}

	// 3. Margen.
	if ind, ok := indicadorPorClave(rep.Indicadores, "margen_pct"); ok && ing > 0 && len(ind.Comparaciones) > 0 {
		dif := ind.Comparaciones[0].Diferencia
		tipo := "info"
		if dif >= 1 {
			tipo = "positivo"
		} else if dif <= -1 {
			tipo = "negativo"
		}
		agregar(tipo, fmt.Sprintf("Margen neto de %s (%s%s puntos frente %s).", pctTexto(ind.Valor), signo(dif),
			strings.Replace(fmt.Sprintf("%.1f", math.Abs(dif)), ".", ",", 1), contra))
	}

	// 4. Mes en curso o punto de equilibrio.
	if m := rep.MesEnCurso; m != nil && m.Ingresos > 0 {
		texto := fmt.Sprintf("En lo que va del mes se cobraron %s (promedio %s por día).", dineroTexto(moneda, m.Ingresos),
			dineroTexto(moneda, m.PromedioDiario))
		if m.VariacionAlCortePct != nil {
			texto += fmt.Sprintf(" Frente al mismo día del mes anterior: %s%s.", signo(*m.VariacionAlCortePct), pctAbs(*m.VariacionAlCortePct))
		}
		agregar("info", texto)
		if m.ProyeccionVsMesAnteriorPct != nil {
			tipo := "positivo"
			if *m.ProyeccionVsMesAnteriorPct < 0 {
				tipo = "negativo"
			}
			agregar(tipo, fmt.Sprintf("Al ritmo actual el mes cerraría con %s de ingresos (%s%s frente al mes anterior completo).",
				dineroTexto(moneda, m.ProyeccionIngresos), signo(*m.ProyeccionVsMesAnteriorPct), pctAbs(*m.ProyeccionVsMesAnteriorPct)))
		}
	}
	if pe := rep.PuntoEquilibrio; pe != nil && pe.IngresosEquilibrio != nil && *pe.IngresosEquilibrio > 0 && pe.AlcanzadoPct != nil {
		if *pe.AlcanzadoPct < 100 {
			agregar("alerta", fmt.Sprintf("Los ingresos cubrieron el %s del punto de equilibrio (%s): faltaron %s para cubrir todos los egresos.",
				pctTexto(*pe.AlcanzadoPct), dineroTexto(moneda, *pe.IngresosEquilibrio), dineroTexto(moneda, -*pe.Holgura)))
		} else {
			agregar("positivo", fmt.Sprintf("Se superó el punto de equilibrio (%s) en %s.", dineroTexto(moneda, *pe.IngresosEquilibrio),
				dineroTexto(moneda, *pe.Holgura)))
		}
	}

	// 5. Egresos.
	if len(rep.Egresos) > 0 && rep.Egresos[0].Valor > 0 {
		e := rep.Egresos[0]
		agregar("info", fmt.Sprintf("El mayor egreso fue %s: %s (%s de los egresos).", e.Categoria, dineroTexto(moneda, e.Valor), pctTexto(e.PctEgresos)))
		var mayor *models.CategoriaEgreso
		for i := range rep.Egresos {
			c := &rep.Egresos[i]
			if c.VariacionPct != nil && *c.VariacionPct >= 25 && c.Valor-c.Anterior >= 0.05*actual.fin.egresos() &&
				(mayor == nil || c.Valor-c.Anterior > mayor.Valor-mayor.Anterior) {
				mayor = c
			}
		}
		if mayor != nil {
			agregar("negativo", fmt.Sprintf("%s subió %s frente %s (%s más).", mayor.Categoria, pctAbs(*mayor.VariacionPct), contra,
				dineroTexto(moneda, mayor.Valor-mayor.Anterior)))
		}
	}
	if pendientes > 0.005 {
		agregar("alerta", fmt.Sprintf("Hay %s en egresos pendientes de pago en el periodo.", dineroTexto(moneda, pendientes)))
	}

	// 6. Mezcla de ingresos.
	if len(rep.Ingresos.PorLinea) > 0 && rep.Ingresos.PorLinea[0].Valor > 0 {
		l := rep.Ingresos.PorLinea[0]
		agregar("info", fmt.Sprintf("%s aportó el %s de lo cobrado (%s).", l.Nombre, pctTexto(l.ParticipacionPct), dineroTexto(moneda, l.Valor)))
	}

	// 7. Personal.
	p := rep.Personal
	if len(p.Ranking) > 0 && p.Ranking[0].Produccion > 0 {
		top := p.Ranking[0]
		agregar("positivo", fmt.Sprintf("%s lideró la producción con %s (%s del equipo, %d atenciones).", top.Nombre,
			dineroTexto(moneda, top.Produccion), pctTexto(top.ParticipacionPct), top.Atenciones))
		var crece *models.PersonaPeriodo
		for i := range p.Ranking {
			x := &p.Ranking[i]
			if x.VariacionProduccionPct != nil && *x.VariacionProduccionPct >= 10 && x.Atenciones >= 2 &&
				(crece == nil || *x.VariacionProduccionPct > *crece.VariacionProduccionPct) {
				crece = x
			}
		}
		if crece != nil && crece.Clave != top.Clave {
			agregar("positivo", fmt.Sprintf("%s fue quien más creció: producción %s%s frente %s.", crece.Nombre,
				signo(*crece.VariacionProduccionPct), pctAbs(*crece.VariacionProduccionPct), contra))
		}
	}
	if p.Resumen.ProduccionSobreCosto != nil {
		r := *p.Resumen.ProduccionSobreCosto
		tipo := "info"
		if r < 1 {
			tipo = "alerta"
		}
		agregar(tipo, fmt.Sprintf("Cada %s de costo laboral del personal que atendió produjo %s en servicios.",
			dineroTexto(moneda, 1), dineroTexto(moneda, r)))
	}
	if p.Resumen.VariacionAtencionesPct != nil && math.Abs(*p.Resumen.VariacionAtencionesPct) >= 10 {
		tipo := "positivo"
		verbo := "subieron"
		if *p.Resumen.VariacionAtencionesPct < 0 {
			tipo, verbo = "negativo", "bajaron"
		}
		agregar(tipo, fmt.Sprintf("Las atenciones %s %s (%d contra %d).", verbo, pctAbs(*p.Resumen.VariacionAtencionesPct),
			p.Resumen.Atenciones, p.Resumen.AtencionesAnterior))
	}

	// 8. Servicio estrella.
	if len(rep.Servicios) > 0 && rep.Servicios[0].Produccion > 0 {
		s := rep.Servicios[0]
		agregar("info", fmt.Sprintf("El servicio que más produjo fue %s: %s (%s), %d atenciones.", s.Servicio,
			dineroTexto(moneda, s.Produccion), pctTexto(s.ParticipacionPct), s.Atenciones))
	}

	// 9. Locales.
	if len(rep.Locales) > 1 {
		mejor, peor := -1, -1
		for i, l := range rep.Locales {
			if l.Indicadores[0].Valor <= 0 {
				continue
			}
			if mejor < 0 || l.Indicadores[3].Valor > rep.Locales[mejor].Indicadores[3].Valor {
				mejor = i
			}
			if peor < 0 || l.Indicadores[3].Valor < rep.Locales[peor].Indicadores[3].Valor {
				peor = i
			}
		}
		lider := rep.Locales[0]
		if lider.Indicadores[0].Valor > 0 {
			agregar("info", fmt.Sprintf("%s generó el %s de los ingresos de los locales.", lider.Local, pctTexto(lider.ParticipacionIngresosPct)))
		}
		if mejor >= 0 && peor >= 0 && mejor != peor {
			agregar("info", fmt.Sprintf("Mejor margen: %s (%s); menor margen: %s (%s).", rep.Locales[mejor].Local,
				pctTexto(rep.Locales[mejor].Indicadores[3].Valor), rep.Locales[peor].Local, pctTexto(rep.Locales[peor].Indicadores[3].Valor)))
		}
	}
	if generales > 0.005 {
		agregar("info", fmt.Sprintf("%s de egresos generales (sin local) no están en el resultado de cada local.", dineroTexto(moneda, generales)))
	}

	// 10. Clientes y cobranza.
	if ind, ok := indicadorPorClave(rep.Indicadores, "tasa_cancelacion_pct"); ok && ind.Valor >= 15 {
		agregar("alerta", fmt.Sprintf("La tasa de cancelación fue de %s de las citas.", pctTexto(ind.Valor)))
	}
	if rep.Clientes.PorCobrar > 0.005 {
		agregar("info", fmt.Sprintf("Por cobrar a clientes hoy: %s (%s).", dineroTexto(moneda, rep.Clientes.PorCobrar),
			plural(rep.Clientes.ClientesConDeuda, "cliente", "clientes")))
	}
	if rep.Inventario.ItemsBajoStock > 0 {
		agregar("alerta", fmt.Sprintf("%d ítems del inventario están en o bajo su stock mínimo.", rep.Inventario.ItemsBajoStock))
	}
	if n := p.Resumen.AtencionesSinValor; n > 0 {
		agregar("info", fmt.Sprintf("%d atenciones no tienen precio (servicio sin precio en el catálogo): no suman producción.", n))
	}

	// Las alertas primero; el resto conserva su orden.
	ordenados := make([]models.Hallazgo, 0, len(out))
	for _, h := range out {
		if h.Tipo == "alerta" {
			ordenados = append(ordenados, h)
		}
	}
	for _, h := range out {
		if h.Tipo != "alerta" {
			ordenados = append(ordenados, h)
		}
	}
	return ordenados
}

// frenteA pone el articulo delante de la comparacion: "al día anterior (...)", "a la semana anterior (...)".
func frenteA(etiqueta string) string {
	if etiqueta == "" {
		return ""
	}
	minuscula := strings.ToLower(etiqueta[:1]) + etiqueta[1:]
	if strings.HasPrefix(minuscula, "semana") {
		return "a la " + minuscula
	}
	return "al " + minuscula
}

func plural(n int, uno, varios string) string {
	if n == 1 {
		return "1 " + uno
	}
	return fmt.Sprintf("%d %s", n, varios)
}

func signo(v float64) string {
	if v > 0.04 {
		return "+"
	}
	if v < -0.04 {
		return "-"
	}
	return ""
}

func notasReporte(rep *models.ReportePeriodico, principal rangoComparado) []string {
	return []string{
		"Las variaciones de personal, servicios, ingresos por línea y egresos por categoría se comparan con: " + principal.etiqueta + ".",
		"Ingresos: cobros PAGADOS (ventas de caja y cobros a cuenta de clientes) más otros ingresos registrados en finanzas. " +
			"Los ajustes de saldo de clientes no son ingresos. Cada cobro cuenta en el día de " + rep.ZonaHoraria + " en que ocurrió.",
		"Egresos: solo los pagados. Los pendientes se informan aparte y no restan a la utilidad.",
		"Producción del personal: valor de los servicios atendidos, con el precio de la reserva o, si no tiene, el precio por " +
			"sesión del paquete o el precio de catálogo del servicio. Es una estimación del valor generado, no lo cobrado.",
		"Costo laboral: costo para la empresa de la planilla de sueldo de cada mes o, si aún no existe, el sueldo base más el " +
			"aporte patronal, prorrateado por los días del periodo. En cada local se reparte según la parte de las atenciones de la persona.",
		"Punto de equilibrio: egresos fijos divididos por el margen de contribución (ingresos menos egresos variables, sobre ingresos).",
		"Proyección del mes: promedio diario de lo cobrado hasta la fecha multiplicado por los días del mes.",
		"El reporte refleja lo registrado hasta " + rep.GeneradoEn + ". Lo que se registre después aparece al volver a generarlo " +
			"desde el panel (Finanzas > Reportes automáticos).",
	}
}
