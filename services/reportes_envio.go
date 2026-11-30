package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"atrevida-agenda-api/models"
	"atrevida-agenda-api/reportespdf"
	pgsqlrepo "atrevida-agenda-api/repositories/pgsql"
)

// generadorReportes arma un reporte periodico; lo cumple *ReportesPeriodicosService.
type generadorReportes interface {
	GenerarReporteCtx(ctx context.Context, tipo, fecha string) (*models.ReportePeriodico, error)
}

// historialEnvios guarda los envios; lo cumple *pgsqlrepo.ReportesEnviadosRepo.
type historialEnvios interface {
	ReclamarAutomatico(tipo string, desde, hasta time.Time, destinatario string, forzar bool) (int, pgsqlrepo.EstadoReclamo, error)
	RegistrarManual(tipo string, desde, hasta time.Time, destinatario string, solicitadoPor *string) (int, error)
	MarcarEnviado(id int) error
	MarcarError(id int, motivo string) error
	Listar(f pgsqlrepo.FiltroEnvios) ([]pgsqlrepo.EnvioReporteFila, error)
	Contar(f pgsqlrepo.FiltroEnvios) (int, error)
}

// ReportesEnvioService genera los reportes periodicos en PDF y JSON y los envia por correo. El job de las 22:00
// llama a EjecutarProgramado; el panel puede descargar o reenviar cualquier reporte.
type ReportesEnvioService struct {
	generador generadorReportes
	historial historialEnvios
	// Correo envia los mensajes; sin configurar, cada envio queda con error.
	Correo EnviadorCorreo
	// Destinatarios de los reportes (REPORTES_DESTINO).
	Destinatarios []string
	// Habilitado activa el envio automatico nocturno (REPORTES_HABILITADO=true). El reenvio manual no depende de esto.
	Habilitado bool
	// Ubicacion devuelve la zona horaria del negocio.
	Ubicacion func() *time.Location
	// MargenPorReporte es el tiempo maximo que se exige que quede antes del limite de la invocacion para empezar otro
	// reporte. El primero de cada invocacion siempre se intenta; los siguientes, solo si queda al menos 1,5 veces lo que
	// tardo el anterior (con un minimo de 2 s y un maximo de MargenPorReporte). Si no alcanza, el reporte queda
	// PENDIENTE y la invocacion termina con error para que el Scheduler la reintente: lo ya enviado no se repite. Asi el
	// job avanza aunque el timeout del Lambda sea corto y nunca se corta a la mitad de un envio por falta de tiempo.
	MargenPorReporte time.Duration
	// Ahora es el reloj; solo se cambia en pruebas.
	Ahora func() time.Time
}

// MargenPorReporteDefecto alcanza de sobra para armar un reporte (una sola lectura a la base) y enviarlo.
const MargenPorReporteDefecto = 8 * time.Second

func NewReportesEnvioService(generador generadorReportes, historial historialEnvios) *ReportesEnvioService {
	return &ReportesEnvioService{
		generador: generador, historial: historial, Ahora: time.Now, MargenPorReporte: MargenPorReporteDefecto,
		Ubicacion: func() *time.Location { return time.FixedZone("America/La_Paz", -4*3600) },
	}
}

// ResultadoEnvio dice que paso con un reporte.
type ResultadoEnvio struct {
	// Tipo del reporte: diario, semanal o mensual.
	Tipo string `json:"tipo" example:"diario"`
	// Primer dia del periodo (YYYY-MM-DD).
	Desde string `json:"desde" example:"2026-11-29"`
	// Ultimo dia del periodo (YYYY-MM-DD).
	Hasta string `json:"hasta" example:"2026-11-29"`
	// ENVIADO; OMITIDO (ya se habia enviado); ERROR; EN_CURSO (otro proceso lo esta enviando) o PENDIENTE (no alcanzo
	// el tiempo de la invocacion). Los tres ultimos se reintentan.
	Estado string `json:"estado" example:"ENVIADO" enums:"ENVIADO,OMITIDO,ERROR,EN_CURSO,PENDIENTE"`
	// Detalle del error o del motivo por el que se omitio.
	Detalle string `json:"detalle,omitempty" example:"ya se envio"`
	// ID del registro en el historial; 0 si se omitio.
	EnvioID int `json:"envio_id,omitempty" example:"12"`
}

// OpcionesEjecucion cambian lo que hace el job (para pruebas o para recuperar una noche que fallo).
type OpcionesEjecucion struct {
	// Fecha (YYYY-MM-DD) que se reporta; vacia = el dia de la hora programada.
	Fecha string
	// Tipos a enviar; vacio = los que tocan ese dia (diario siempre, semanal el domingo, mensual el ultimo dia).
	Tipos []string
	// Forzar reenvia aunque ya se haya enviado.
	Forzar bool
}

// ErrReportesDeshabilitados: el envio automatico esta apagado.
var ErrReportesDeshabilitados = errors.New("el envio automatico de reportes esta deshabilitado (REPORTES_HABILITADO no es true)")

func (s *ReportesEnvioService) destinatario() string { return strings.Join(s.Destinatarios, ", ") }

// margenNecesario es el tiempo que debe quedar para empezar otro reporte, segun lo que tardo el anterior.
func (s *ReportesEnvioService) margenNecesario(anterior time.Duration) time.Duration {
	m := anterior * 3 / 2
	if m < 2*time.Second {
		m = 2 * time.Second
	}
	if s.MargenPorReporte > 0 && m > s.MargenPorReporte {
		m = s.MargenPorReporte
	}
	return m
}

// RequiereReintento dice si algun reporte quedo sin enviar (error, en curso o sin tiempo).
func RequiereReintento(resultados []ResultadoEnvio) bool {
	for _, r := range resultados {
		if r.Estado == "ERROR" || r.Estado == "EN_CURSO" || r.Estado == "PENDIENTE" {
			return true
		}
	}
	return false
}

// EjecutarProgramado es el job nocturno: decide que reportes tocan el dia de la hora programada y envia cada uno una
// sola vez. Si uno falla, los demas se envian igual y el fallido queda con su error para reintentarlo. Si ctx tiene
// un limite (el timeout del Lambda), no empieza un reporte si no alcanza el tiempo (ver MargenPorReporte): lo deja
// PENDIENTE.
func (s *ReportesEnvioService) EjecutarProgramado(ctx context.Context, programado time.Time, op OpcionesEjecucion) ([]ResultadoEnvio, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if !s.Habilitado {
		return nil, ErrReportesDeshabilitados
	}
	if programado.IsZero() {
		programado = s.Ahora()
	}
	dia := soloFecha(programado.In(s.Ubicacion()))
	if f := strings.TrimSpace(op.Fecha); f != "" {
		t, err := time.Parse(fechaISO, f)
		if err != nil {
			return nil, errors.New("fecha debe tener formato YYYY-MM-DD")
		}
		dia = t
	}
	tipos := reportesQueTocan(dia)
	if len(op.Tipos) > 0 {
		tipos = []string{}
		for _, t := range op.Tipos {
			norm, err := NormalizarTipoReporte(t)
			if err != nil {
				return nil, err
			}
			tipos = append(tipos, norm)
		}
	}

	resultados := make([]ResultadoEnvio, 0, len(tipos))
	intentados := 0
	var ultimo time.Duration
	for _, tipo := range tipos {
		plan, err := planificarReporte(tipo, dia)
		if err != nil {
			return resultados, err
		}
		res := ResultadoEnvio{Tipo: tipo, Desde: plan.actual.desde.Format(fechaISO), Hasta: plan.actual.hasta.Format(fechaISO)}
		if limite, ok := ctx.Deadline(); ok && intentados > 0 && time.Until(limite) < s.margenNecesario(ultimo) {
			res.Estado, res.Detalle = "PENDIENTE", "no alcanzo el tiempo de esta ejecucion; se envia en el reintento"
			resultados = append(resultados, res)
			continue
		}
		id, estado, err := s.historial.ReclamarAutomatico(tipo, plan.actual.desde, plan.actual.hasta, s.destinatario(), op.Forzar)
		if err != nil {
			res.Estado, res.Detalle = "ERROR", err.Error()
			resultados = append(resultados, res)
			continue
		}
		switch estado {
		case pgsqlrepo.ReclamoYaEnviado:
			res.Estado, res.Detalle = "OMITIDO", "ya se envio"
			resultados = append(resultados, res)
			continue
		case pgsqlrepo.ReclamoEnCurso:
			res.Estado, res.Detalle = "EN_CURSO", "otro proceso lo esta enviando"
			resultados = append(resultados, res)
			continue
		}
		res.EnvioID = id
		inicio := time.Now()
		s.enviarYRegistrar(ctx, &res, id, tipo, dia.Format(fechaISO), cuandoSeEnvia(tipo))
		ultimo = time.Since(inicio)
		intentados++
		resultados = append(resultados, res)
	}
	for _, r := range resultados {
		log.Printf("[reportes] %s %s..%s: %s %s", r.Tipo, r.Desde, r.Hasta, r.Estado, r.Detalle)
	}
	return resultados, nil
}

// EnviarManual envia ahora un reporte pedido desde el panel, aunque ya se haya enviado.
func (s *ReportesEnvioService) EnviarManual(ctx context.Context, tipo, fecha, solicitadoPor string) (ResultadoEnvio, error) {
	tipo, err := NormalizarTipoReporte(tipo)
	if err != nil {
		return ResultadoEnvio{}, err
	}
	hoy := soloFecha(s.Ahora().In(s.Ubicacion()))
	ref := hoy
	if fecha = strings.TrimSpace(fecha); fecha != "" {
		if ref, err = time.Parse(fechaISO, fecha); err != nil {
			return ResultadoEnvio{}, errors.New("fecha debe tener formato YYYY-MM-DD")
		}
		if ref.After(hoy) {
			return ResultadoEnvio{}, errors.New("fecha no puede ser futura")
		}
	}
	plan, err := planificarReporte(tipo, ref)
	if err != nil {
		return ResultadoEnvio{}, err
	}
	var quien *string
	if q := strings.TrimSpace(solicitadoPor); q != "" {
		quien = &q
	}
	id, err := s.historial.RegistrarManual(tipo, plan.actual.desde, plan.actual.hasta, s.destinatario(), quien)
	if err != nil {
		return ResultadoEnvio{}, err
	}
	res := ResultadoEnvio{Tipo: tipo, Desde: plan.actual.desde.Format(fechaISO), Hasta: plan.actual.hasta.Format(fechaISO), EnvioID: id}
	nota := "Enviado a pedido desde el panel"
	if quien != nil {
		nota += " por " + *quien
	}
	s.enviarYRegistrar(ctx, &res, id, tipo, ref.Format(fechaISO), nota+".")
	return res, nil
}

// enviarYRegistrar genera, envia y deja el resultado en el historial. Nunca devuelve error: lo anota en res.
func (s *ReportesEnvioService) enviarYRegistrar(ctx context.Context, res *ResultadoEnvio, id int, tipo, fecha, nota string) {
	err := s.enviar(ctx, tipo, fecha, nota)
	if err != nil {
		res.Estado, res.Detalle = "ERROR", err.Error()
		if errMarcar := s.historial.MarcarError(id, err.Error()); errMarcar != nil {
			log.Printf("[reportes] %v", errMarcar)
		}
		return
	}
	res.Estado = "ENVIADO"
	if errMarcar := s.historial.MarcarEnviado(id); errMarcar != nil {
		log.Printf("[reportes] %v", errMarcar)
	}
}

func (s *ReportesEnvioService) enviar(ctx context.Context, tipo, fecha, nota string) error {
	if s.Correo == nil {
		return ErrCorreoNoConfigurado
	}
	if len(s.Destinatarios) == 0 {
		return errors.New("no hay destinatarios: falta REPORTES_DESTINO en el servidor")
	}
	arch, err := s.Archivos(ctx, tipo, fecha)
	if err != nil {
		return err
	}
	return s.Correo.Enviar(MensajeCorreo{
		Para:   s.Destinatarios,
		Asunto: AsuntoReporte(arch.Reporte),
		Texto:  reportespdf.ResumenTexto(arch.Reporte, arch.Nombre+".pdf", arch.Nombre+".json", nota),
		Adjuntos: []Adjunto{
			{Nombre: arch.Nombre + ".pdf", Tipo: "application/pdf", Datos: arch.PDF},
			{Nombre: arch.Nombre + ".json", Tipo: "application/json", Datos: arch.JSON},
		},
	})
}

// ArchivosReporte son el reporte y sus dos archivos.
type ArchivosReporte struct {
	Reporte *models.ReportePeriodico
	// Nombre base sin extension: reporte-diario-2026-11-29.
	Nombre string
	PDF    []byte
	JSON   []byte
}

// Archivos genera el reporte y sus archivos PDF y JSON.
func (s *ReportesEnvioService) Archivos(ctx context.Context, tipo, fecha string) (*ArchivosReporte, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	rep, err := s.generador.GenerarReporteCtx(ctx, tipo, fecha)
	if err != nil {
		return nil, err
	}
	pdf, err := reportespdf.Generar(rep)
	if err != nil {
		return nil, err
	}
	js, err := json.MarshalIndent(rep, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("no se pudo generar el JSON del reporte: %w", err)
	}
	return &ArchivosReporte{Reporte: rep, Nombre: NombreArchivoReporte(rep), PDF: pdf, JSON: js}, nil
}

// NombreArchivoReporte: reporte-diario-2026-11-29, reporte-semanal-2026-11-23_2026-11-29, reporte-mensual-2026-11.
func NombreArchivoReporte(rep *models.ReportePeriodico) string {
	switch rep.Tipo {
	case ReporteDiario:
		return "reporte-diario-" + rep.Desde
	case ReporteMensual:
		if len(rep.Desde) >= 7 {
			return "reporte-mensual-" + rep.Desde[:7]
		}
	}
	return "reporte-" + rep.Tipo + "-" + rep.Desde + "_" + rep.Hasta
}

// AsuntoReporte: [Atrevida] Reporte diario 2026-11-29.
func AsuntoReporte(rep *models.ReportePeriodico) string {
	switch rep.Tipo {
	case ReporteDiario:
		return "[Atrevida] Reporte diario " + rep.Desde
	case ReporteSemanal:
		return "[Atrevida] Reporte semanal " + rep.Desde + " al " + rep.Hasta
	default:
		if len(rep.Desde) >= 7 {
			return "[Atrevida] Reporte mensual " + rep.Desde[:7]
		}
		return "[Atrevida] Reporte " + rep.Tipo
	}
}

func cuandoSeEnvia(tipo string) string {
	switch tipo {
	case ReporteSemanal:
		return "Este reporte se envía automáticamente todos los domingos a las 22:00."
	case ReporteMensual:
		return "Este reporte se envía automáticamente el último día de cada mes a las 22:00."
	default:
		return "Este reporte se envía automáticamente todos los días a las 22:00."
	}
}

// FiltroEnviosInput filtra y pagina el historial de envios.
type FiltroEnviosInput struct {
	Tipo      string
	PageLimit int
	Offset    int
}

func (f FiltroEnviosInput) aRepo() (pgsqlrepo.FiltroEnvios, error) {
	tipo := ""
	if strings.TrimSpace(f.Tipo) != "" {
		t, err := NormalizarTipoReporte(f.Tipo)
		if err != nil {
			return pgsqlrepo.FiltroEnvios{}, err
		}
		tipo = t
	}
	return pgsqlrepo.FiltroEnvios{Tipo: tipo, PageLimit: f.PageLimit, Offset: f.Offset}, nil
}

// ListarEnvios devuelve una pagina del historial, del mas reciente al mas antiguo.
func (s *ReportesEnvioService) ListarEnvios(f FiltroEnviosInput) ([]models.EnvioReporte, error) {
	filtro, err := f.aRepo()
	if err != nil {
		return nil, err
	}
	filas, err := s.historial.Listar(filtro)
	if err != nil {
		return nil, err
	}
	loc := s.Ubicacion()
	out := make([]models.EnvioReporte, 0, len(filas))
	for _, x := range filas {
		e := models.EnvioReporte{
			ID: x.ID, Tipo: x.Tipo, Desde: x.Desde.Format(fechaISO), Hasta: x.Hasta.Format(fechaISO), Origen: x.Origen,
			Estado: x.Estado, Destinatario: x.Destinatario, Intentos: x.Intentos, Error: x.Error,
			SolicitadoPor: x.SolicitadoPor, CreadoEn: x.CreadoEn.In(loc).Format(time.RFC3339),
		}
		if x.EnviadoEn != nil {
			t := x.EnviadoEn.In(loc).Format(time.RFC3339)
			e.EnviadoEn = &t
		}
		out = append(out, e)
	}
	return out, nil
}

// ContarEnvios cuenta el historial con el filtro.
func (s *ReportesEnvioService) ContarEnvios(f FiltroEnviosInput) (int, error) {
	filtro, err := f.aRepo()
	if err != nil {
		return 0, err
	}
	return s.historial.Contar(filtro)
}

// Estado es la configuracion visible en el panel (sin secretos).
type EstadoReportes struct {
	// Si el envio automatico nocturno esta activo.
	Habilitado bool `json:"habilitado" example:"true"`
	// Si hay cuenta de correo configurada.
	CorreoConfigurado bool `json:"correo_configurado" example:"true"`
	// A quien se envian.
	Destinatarios []string `json:"destinatarios" example:"atrevidafit.21@gmail.com"`
	// Hora de envio en la zona del negocio.
	Hora string `json:"hora" example:"22:00"`
}

// Estado describe la configuracion actual, sin secretos.
func (s *ReportesEnvioService) Estado() EstadoReportes {
	configurado := false
	if smtpCorreo, ok := s.Correo.(*SMTPCorreo); ok {
		configurado = smtpCorreo.Config.Configurado()
	} else if s.Correo != nil {
		configurado = true
	}
	dest := s.Destinatarios
	if dest == nil {
		dest = []string{}
	}
	return EstadoReportes{Habilitado: s.Habilitado, CorreoConfigurado: configurado, Destinatarios: dest, Hora: "22:00"}
}
