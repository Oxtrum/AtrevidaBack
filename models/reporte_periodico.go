package models

// ReportePeriodico es el reporte gerencial diario, semanal o mensual que se envia por correo en PDF y en JSON. Se
// centra en el dinero (resultados, mezcla de ingresos, egresos, proyeccion) y en el rendimiento del personal. El JSON
// es este mismo struct: sus claves son estables (Version sube si cambian) para que una IA o una planilla lo lean
// siempre igual. Ninguna lista se recorta ni se agrupa en "otros". No incluye datos personales de clientes.
type ReportePeriodico struct {
	// Version del formato del JSON; sube si cambia alguna clave.
	Version int `json:"version" example:"2"`
	// Tipo del reporte: diario, semanal o mensual.
	Tipo string `json:"tipo" example:"diario" enums:"diario,semanal,mensual"`
	// Titulo legible del reporte.
	Titulo string `json:"titulo" example:"Reporte diario del domingo 29 de noviembre de 2026"`
	// Primer dia del periodo (YYYY-MM-DD).
	Desde string `json:"desde" example:"2026-11-29"`
	// Ultimo dia del periodo (YYYY-MM-DD).
	Hasta string `json:"hasta" example:"2026-11-29"`
	// Periodos contra los que se compara; el primero es la comparacion principal.
	Comparaciones []PeriodoComparado `json:"comparaciones"`
	// Momento en que se genero, en la zona horaria del negocio (RFC 3339).
	GeneradoEn string `json:"generado_en" example:"2026-11-29T22:00:05-04:00"`
	// Zona horaria del negocio: los cobros se asignan al dia de esta zona.
	ZonaHoraria string `json:"zona_horaria" example:"America/La_Paz"`
	// Moneda de todos los montos.
	Moneda string `json:"moneda" example:"Bs"`
	// Lo mas importante del periodo, en frases cortas, de lo mas relevante a lo menos.
	Hallazgos []Hallazgo `json:"hallazgos"`
	// Indicadores clave (tablero ejecutivo) con sus comparaciones.
	Indicadores []IndicadorPeriodo `json:"indicadores"`
	// Estado de resultados del periodo, linea por linea, con sus comparaciones.
	EstadoResultados []LineaResultado `json:"estado_resultados"`
	// De donde vienen los ingresos: por linea de negocio y por metodo de pago.
	Ingresos MezclaIngresos `json:"ingresos"`
	// Egresos pagados por categoria, comparados con la comparacion principal.
	Egresos []CategoriaEgreso `json:"egresos"`
	// Mes en curso hasta la fecha y proyeccion al cierre (solo diario y semanal).
	MesEnCurso *MesEnCurso `json:"mes_en_curso,omitempty"`
	// Punto de equilibrio del mes (solo mensual).
	PuntoEquilibrio *PuntoEquilibrio `json:"punto_equilibrio,omitempty"`
	// Evolucion: ultimos 7 dias (diario), semanas del mes (semanal) o ultimos 6 meses (mensual).
	Tendencia TendenciaPeriodo `json:"tendencia"`
	// Rendimiento del personal, en general y por local.
	Personal PersonalPeriodo `json:"personal"`
	// Servicios realizados (atenciones registradas), del que mas produjo al que menos.
	Servicios []ServicioPeriodo `json:"servicios"`
	// Resultados por local con sus comparaciones.
	Locales []LocalPeriodo `json:"locales"`
	// Indicadores agregados de clientes (sin nombres).
	Clientes ClientesPeriodo `json:"clientes"`
	// Inventario de hoy y costo de los insumos consumidos en el periodo.
	Inventario InventarioPeriodo `json:"inventario"`
	// Como se calcula cada numero.
	Notas []string `json:"notas"`
}

// PeriodoComparado es un periodo contra el que se compara el reporte.
type PeriodoComparado struct {
	// Clave estable: anterior, semana_pasada o anio_pasado.
	Clave string `json:"clave" example:"anterior"`
	// Nombre legible.
	Etiqueta string `json:"etiqueta" example:"Día anterior (sáb 28/11)"`
	// Primer dia (YYYY-MM-DD).
	Desde string `json:"desde" example:"2026-11-28"`
	// Ultimo dia (YYYY-MM-DD).
	Hasta string `json:"hasta" example:"2026-11-28"`
}

// Hallazgo es una conclusion del periodo en una frase.
type Hallazgo struct {
	// positivo, negativo, alerta o info.
	Tipo string `json:"tipo" example:"positivo" enums:"positivo,negativo,alerta,info"`
	// La frase.
	Texto string `json:"texto" example:"Los ingresos subieron 23,4 % frente al día anterior."`
}

// IndicadorPeriodo es un numero clave del periodo con su valor en cada periodo comparado.
type IndicadorPeriodo struct {
	// Clave estable del indicador (ingresos_total, utilidad_neta, produccion_personal...).
	Clave string `json:"clave" example:"ingresos_total"`
	// Nombre legible.
	Nombre string `json:"nombre" example:"Ingresos totales"`
	// Unidad: moneda, cantidad, decimal o porcentaje.
	Unidad string `json:"unidad" example:"moneda" enums:"moneda,cantidad,decimal,porcentaje"`
	// true si subir es bueno (ingresos); false si subir es malo (egresos, cancelaciones).
	MayorEsMejor bool `json:"mayor_es_mejor" example:"true"`
	// Valor del periodo.
	Valor float64 `json:"valor" example:"1850.5"`
	// Valor en cada periodo comparado, en el mismo orden que ReportePeriodico.Comparaciones.
	Comparaciones []ValorComparado `json:"comparaciones"`
}

// ValorComparado es el valor de un indicador en un periodo comparado.
type ValorComparado struct {
	// Clave del periodo comparado.
	Clave string `json:"clave" example:"anterior"`
	// Valor en ese periodo.
	Valor float64 `json:"valor" example:"1500"`
	// Valor actual menos este valor (en puntos si la unidad es porcentaje).
	Diferencia float64 `json:"diferencia" example:"350.5"`
	// Variacion porcentual; null si el valor comparado es 0 o la unidad es porcentaje.
	VariacionPct *float64 `json:"variacion_pct" example:"23.4"`
}

// LineaResultado es una linea del estado de resultados.
type LineaResultado struct {
	IndicadorPeriodo
	// 0 = detalle, 1 = subtotal, 2 = resultado.
	Nivel int `json:"nivel" example:"1"`
	// Valor como porcentaje de los ingresos totales del periodo; null si no hubo ingresos.
	PctIngresos *float64 `json:"pct_ingresos" example:"42.1"`
}

// MezclaIngresos dice de donde viene el dinero cobrado.
type MezclaIngresos struct {
	// Por linea de negocio: servicios, paquetes, productos, cobros de cuenta, otros.
	PorLinea []Participacion `json:"por_linea"`
	// Por metodo de pago.
	PorMetodo []Participacion `json:"por_metodo"`
}

// Participacion es una parte de un total con su comparacion.
type Participacion struct {
	// Clave estable.
	Clave string `json:"clave" example:"servicios"`
	// Nombre legible.
	Nombre string `json:"nombre" example:"Servicios"`
	// Monto del periodo.
	Valor float64 `json:"valor" example:"1200"`
	// Parte del total del periodo.
	ParticipacionPct float64 `json:"participacion_pct" example:"64.8"`
	// Monto en la comparacion principal.
	Anterior float64 `json:"anterior" example:"1000"`
	// Variacion porcentual; null si antes fue 0.
	VariacionPct *float64 `json:"variacion_pct" example:"20"`
	// Cantidad (pagos, unidades) en el periodo.
	Cantidad int `json:"cantidad" example:"12"`
}

// CategoriaEgreso es una categoria de egresos pagados.
type CategoriaEgreso struct {
	// Nombre de la categoria.
	Categoria string `json:"categoria" example:"Sueldos y personal"`
	// FIJO o VARIABLE.
	Clase string `json:"clase" example:"FIJO"`
	// Monto pagado en el periodo.
	Valor float64 `json:"valor" example:"9000"`
	// Parte de los egresos del periodo.
	PctEgresos float64 `json:"pct_egresos" example:"45.2"`
	// Parte de los ingresos del periodo; null si no hubo ingresos.
	PctIngresos *float64 `json:"pct_ingresos" example:"30.1"`
	// Monto en la comparacion principal.
	Anterior float64 `json:"anterior" example:"8500"`
	// Variacion porcentual; null si antes fue 0.
	VariacionPct *float64 `json:"variacion_pct" example:"5.9"`
}

// MesEnCurso es el mes del reporte desde el dia 1 hasta la fecha del reporte, con su proyeccion lineal al cierre.
type MesEnCurso struct {
	// Mes (YYYY-MM).
	Mes string `json:"mes" example:"2026-11"`
	// Ultimo dia incluido (YYYY-MM-DD).
	Corte string `json:"corte" example:"2026-11-29"`
	// Dias del mes transcurridos hasta el corte.
	DiasTranscurridos int `json:"dias_transcurridos" example:"29"`
	// Dias del mes.
	DiasDelMes int `json:"dias_del_mes" example:"30"`
	// Ingresos del mes hasta el corte.
	Ingresos float64 `json:"ingresos" example:"45000"`
	// Egresos pagados del mes hasta el corte.
	Egresos float64 `json:"egresos" example:"30000"`
	// Ingresos menos egresos hasta el corte.
	Utilidad float64 `json:"utilidad" example:"15000"`
	// Ingreso promedio por dia transcurrido.
	PromedioDiario float64 `json:"promedio_diario" example:"1551.72"`
	// Ingresos del mes si se mantiene el promedio diario.
	ProyeccionIngresos float64 `json:"proyeccion_ingresos" example:"46551.72"`
	// Ingresos del mes anterior completo.
	MesAnteriorIngresos float64 `json:"mes_anterior_ingresos" example:"42000"`
	// Ingresos del mes anterior hasta el mismo dia.
	MesAnteriorAlCorte float64 `json:"mes_anterior_al_corte" example:"40000"`
	// Variacion contra el mes anterior al mismo dia; null si fue 0.
	VariacionAlCortePct *float64 `json:"variacion_al_corte_pct" example:"12.5"`
	// Variacion de la proyeccion contra el mes anterior completo; null si fue 0.
	ProyeccionVsMesAnteriorPct *float64 `json:"proyeccion_vs_mes_anterior_pct" example:"10.8"`
}

// PuntoEquilibrio son los ingresos que cubren todos los egresos del mes con la estructura de costos actual.
type PuntoEquilibrio struct {
	// Egresos fijos pagados del mes.
	EgresosFijos float64 `json:"egresos_fijos" example:"20000"`
	// Egresos variables pagados del mes.
	EgresosVariables float64 `json:"egresos_variables" example:"8000"`
	// (Ingresos - egresos variables) / ingresos.
	MargenContribucionPct float64 `json:"margen_contribucion_pct" example:"82.2"`
	// Egresos fijos / margen de contribucion; null si el margen de contribucion no es positivo.
	IngresosEquilibrio *float64 `json:"ingresos_equilibrio" example:"24330.9"`
	// Ingresos del mes / ingresos de equilibrio.
	AlcanzadoPct *float64 `json:"alcanzado_pct" example:"184.9"`
	// Ingresos del mes menos ingresos de equilibrio (positivo = por encima).
	Holgura *float64 `json:"holgura" example:"20669.1"`
}

// TendenciaPeriodo es la evolucion reciente, una fila por dia, semana o mes.
type TendenciaPeriodo struct {
	// Que muestra la tendencia.
	Titulo string `json:"titulo" example:"Últimos 7 días"`
	// Filas de la mas antigua a la mas reciente.
	Filas []FilaTendencia `json:"filas"`
}

// FilaTendencia es un dia, semana o mes de la tendencia.
type FilaTendencia struct {
	// Nombre corto.
	Etiqueta string `json:"etiqueta" example:"dom 29/11"`
	// Primer dia (YYYY-MM-DD).
	Desde string `json:"desde" example:"2026-11-29"`
	// Ultimo dia (YYYY-MM-DD).
	Hasta string `json:"hasta" example:"2026-11-29"`
	// true en la fila del periodo del reporte.
	EsActual bool `json:"es_actual" example:"true"`
	// Ingresos totales.
	Ingresos float64 `json:"ingresos" example:"1850.5"`
	// Egresos pagados.
	Egresos float64 `json:"egresos" example:"300"`
	// Ingresos menos egresos.
	Utilidad float64 `json:"utilidad" example:"1550.5"`
	// Margen (utilidad / ingresos); null si no hubo ingresos.
	MargenPct *float64 `json:"margen_pct" example:"83.8"`
	// Ingreso promedio por pago.
	TicketPromedio float64 `json:"ticket_promedio" example:"102.8"`
	// Atenciones registradas.
	Atenciones int `json:"atenciones" example:"14"`
}

// PersonalPeriodo es el rendimiento del personal, comparado con la comparacion principal.
type PersonalPeriodo struct {
	// Todo el equipo.
	Resumen ResumenPersonal `json:"resumen"`
	// Cada persona, de la que mas atendio a la que menos.
	Ranking []PersonaPeriodo `json:"ranking"`
	// El mismo analisis por local.
	Locales []PersonalLocal `json:"locales"`
}

// ResumenPersonal son los totales del equipo.
type ResumenPersonal struct {
	// Atenciones registradas.
	Atenciones int `json:"atenciones" example:"124"`
	// Atenciones en la comparacion principal.
	AtencionesAnterior int `json:"atenciones_anterior" example:"110"`
	// Variacion de atenciones; null si antes fue 0.
	VariacionAtencionesPct *float64 `json:"variacion_atenciones_pct" example:"12.7"`
	// Personas que atendieron.
	Personas int `json:"personas" example:"6"`
	// Valor de los servicios atendidos (precio de la reserva, del paquete por sesion o de catalogo).
	Produccion float64 `json:"produccion" example:"24800"`
	// Produccion en la comparacion principal.
	ProduccionAnterior float64 `json:"produccion_anterior" example:"22000"`
	// Variacion de la produccion; null si antes fue 0.
	VariacionProduccionPct *float64 `json:"variacion_produccion_pct" example:"12.7"`
	// Produccion por atencion.
	ProduccionPorAtencion float64 `json:"produccion_por_atencion" example:"200"`
	// Atenciones por persona.
	AtencionesPorPersona float64 `json:"atenciones_por_persona" example:"20.7"`
	// Costo laboral del periodo de las personas registradas en RRHH (planilla o sueldo prorrateado).
	CostoLaboral float64 `json:"costo_laboral" example:"8000"`
	// Produccion de esas personas dividida por su costo laboral; null si no hay costo.
	ProduccionSobreCosto *float64 `json:"produccion_sobre_costo" example:"3.1"`
	// Minutos atendidos (con hora de inicio y fin).
	MinutosAtendidos int `json:"minutos_atendidos" example:"7440"`
	// Atenciones cuyo servicio no tiene precio: no suman produccion.
	AtencionesSinValor int `json:"atenciones_sin_valor" example:"3"`
}

// PersonaPeriodo es el rendimiento de una persona.
type PersonaPeriodo struct {
	// Puesto en el ranking por atenciones.
	Posicion int `json:"posicion" example:"1"`
	// Clave estable de la persona: e<id> si esta en RRHH, n<nombre> si no.
	Clave string `json:"clave" example:"e4"`
	// Nombre.
	Nombre string `json:"nombre" example:"Maria Rojas"`
	// Cargo en RRHH.
	Cargo string `json:"cargo" example:"Masajista"`
	// Locales donde atendio.
	Locales string `json:"locales" example:"SAN MARTIN"`
	// Atenciones del periodo.
	Atenciones int `json:"atenciones" example:"38"`
	// Atenciones en la comparacion principal.
	AtencionesAnterior int `json:"atenciones_anterior" example:"31"`
	// Variacion de atenciones; null si antes fue 0.
	VariacionAtencionesPct *float64 `json:"variacion_atenciones_pct" example:"22.6"`
	// Dias con al menos una atencion.
	DiasTrabajados int `json:"dias_trabajados" example:"20"`
	// Atenciones por dia trabajado.
	AtencionesPorDia float64 `json:"atenciones_por_dia" example:"1.9"`
	// Minutos atendidos.
	MinutosAtendidos int `json:"minutos_atendidos" example:"2280"`
	// Clientes distintos atendidos.
	ClientesDistintos int `json:"clientes_distintos" example:"27"`
	// Valor de los servicios que atendio.
	Produccion float64 `json:"produccion" example:"7600"`
	// Produccion en la comparacion principal.
	ProduccionAnterior float64 `json:"produccion_anterior" example:"6200"`
	// Variacion de la produccion; null si antes fue 0.
	VariacionProduccionPct *float64 `json:"variacion_produccion_pct" example:"22.6"`
	// Parte de las atenciones del equipo.
	ParticipacionPct float64 `json:"participacion_pct" example:"30.6"`
	// Produccion por atencion.
	ProduccionPorAtencion float64 `json:"produccion_por_atencion" example:"200"`
	// Costo laboral del periodo; null si no esta en RRHH.
	CostoLaboral *float64 `json:"costo_laboral" example:"2400"`
	// Produccion / costo laboral; null si no hay costo.
	ProduccionSobreCosto *float64 `json:"produccion_sobre_costo" example:"3.2"`
	// Servicio que mas atendio.
	ServicioTop string `json:"servicio_top" example:"Masaje reductor"`
	// Veces que atendio ese servicio.
	ServicioTopCantidad int `json:"servicio_top_cantidad" example:"14"`
	// Todos los servicios que atendio, del que mas veces hizo al que menos.
	Servicios []ServicioPersona `json:"servicios"`
}

// ServicioPersona es un servicio que atendio una persona en el periodo.
type ServicioPersona struct {
	// Nombre del servicio.
	Servicio string `json:"servicio" example:"Masaje reductor"`
	// Veces que lo atendio.
	Atenciones int `json:"atenciones" example:"14"`
	// Parte de las atenciones de esa persona.
	ParticipacionPct float64 `json:"participacion_pct" example:"36.8"`
}

// PersonalLocal es el rendimiento del personal en un local.
type PersonalLocal struct {
	// Nombre del local.
	Local string `json:"local" example:"SAN MARTIN"`
	// Totales del local.
	Resumen ResumenPersonal `json:"resumen"`
	// Cada persona en ese local.
	Ranking []PersonaPeriodo `json:"ranking"`
}

// ServicioPeriodo es un servicio realizado en el periodo.
type ServicioPeriodo struct {
	// Nombre del servicio.
	Servicio string `json:"servicio" example:"Masaje reductor"`
	// Veces que se realizo.
	Atenciones int `json:"atenciones" example:"9"`
	// Veces en la comparacion principal.
	AtencionesAnterior int `json:"atenciones_anterior" example:"7"`
	// Variacion; null si antes fue 0.
	VariacionPct *float64 `json:"variacion_pct" example:"28.6"`
	// Valor de las atenciones de ese servicio.
	Produccion float64 `json:"produccion" example:"1800"`
	// Parte de las atenciones totales.
	ParticipacionPct float64 `json:"participacion_pct" example:"18.4"`
	// Personas distintas que lo realizaron.
	Personas int `json:"personas" example:"3"`
	// Quien lo realizo mas veces.
	TopNombre string `json:"top_nombre" example:"Maria Rojas"`
}

// LocalPeriodo son los indicadores de un local.
type LocalPeriodo struct {
	// Nombre del local.
	Local string `json:"local" example:"SAN MARTIN"`
	// Parte de los ingresos de todos los locales.
	ParticipacionIngresosPct float64 `json:"participacion_ingresos_pct" example:"58.3"`
	// Indicadores del local con sus comparaciones.
	Indicadores []IndicadorPeriodo `json:"indicadores"`
}

// ClientesPeriodo son indicadores agregados de clientes, sin nombres.
type ClientesPeriodo struct {
	// Indicadores con sus comparaciones (atendidos, nuevos, recurrentes, citas, cancelaciones...).
	Indicadores []IndicadorPeriodo `json:"indicadores"`
	// Lo que los clientes deben hoy (cargos pendientes menos su saldo a favor).
	PorCobrar float64 `json:"por_cobrar" example:"3120"`
	// Cuantos clientes deben hoy.
	ClientesConDeuda int `json:"clientes_con_deuda" example:"11"`
	// Dinero que los clientes dejaron a cuenta y todavia no usaron (anticipos).
	SaldoAFavor float64 `json:"saldo_a_favor" example:"900"`
}

// InventarioPeriodo resume el inventario.
type InventarioPeriodo struct {
	// Valor del stock de hoy (a costo de referencia).
	ValorStock float64 `json:"valor_stock" example:"15230.75"`
	// Items en o bajo su stock minimo hoy.
	ItemsBajoStock int `json:"items_bajo_stock" example:"3"`
	// Costo de los insumos consumidos en el periodo (servicios y ventas, netos de reversiones).
	CostoInsumos float64 `json:"costo_insumos" example:"210"`
	// Costo de insumos como porcentaje de los ingresos; null si no hubo ingresos.
	CostoInsumosPctIngresos *float64 `json:"costo_insumos_pct_ingresos" example:"11.3"`
}

// EnvioReporte es un envio por correo de un reporte periodico.
type EnvioReporte struct {
	// ID del envio.
	ID int `db:"id" json:"id" example:"12"`
	// Tipo del reporte: diario, semanal o mensual.
	Tipo string `db:"tipo" json:"tipo" example:"diario"`
	// Primer dia del periodo (YYYY-MM-DD).
	Desde string `db:"desde" json:"desde" example:"2026-11-29"`
	// Ultimo dia del periodo (YYYY-MM-DD).
	Hasta string `db:"hasta" json:"hasta" example:"2026-11-29"`
	// AUTOMATICO (job de las 22:00) o MANUAL (desde el panel).
	Origen string `db:"origen" json:"origen" example:"AUTOMATICO" enums:"AUTOMATICO,MANUAL"`
	// ENVIANDO, ENVIADO o ERROR.
	Estado string `db:"estado" json:"estado" example:"ENVIADO" enums:"ENVIANDO,ENVIADO,ERROR"`
	// A quien se envio.
	Destinatario string `db:"destinatario" json:"destinatario" example:"atrevidafit.21@gmail.com"`
	// Intentos realizados.
	Intentos int `db:"intentos" json:"intentos" example:"1"`
	// Detalle del error si fallo.
	Error *string `db:"error" json:"error,omitempty" example:"no se pudo conectar con el servidor de correo"`
	// Quien lo pidio (solo envios manuales).
	SolicitadoPor *string `db:"solicitado_por" json:"solicitado_por,omitempty" example:"admin"`
	// Cuando se creo el registro.
	CreadoEn string `db:"creado_en" json:"creado_en" example:"2026-11-29T22:00:01-04:00"`
	// Cuando se envio; vacio si no se envio.
	EnviadoEn *string `db:"enviado_en" json:"enviado_en,omitempty" example:"2026-11-29T22:00:06-04:00"`
}
