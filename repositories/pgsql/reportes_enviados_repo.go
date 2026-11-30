package pgsql

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/jmoiron/sqlx"
)

// ReportesEnviadosRepo guarda el historial de envios de los reportes periodicos.
type ReportesEnviadosRepo struct {
	db *sqlx.DB
}

func NewReportesEnviadosRepo(db *sqlx.DB) *ReportesEnviadosRepo { return &ReportesEnviadosRepo{db: db} }

// EnvioReporteFila es una fila del historial.
type EnvioReporteFila struct {
	ID            int        `db:"id"`
	Tipo          string     `db:"tipo"`
	Desde         time.Time  `db:"desde"`
	Hasta         time.Time  `db:"hasta"`
	Origen        string     `db:"origen"`
	Estado        string     `db:"estado"`
	Destinatario  string     `db:"destinatario"`
	Intentos      int        `db:"intentos"`
	Error         *string    `db:"error"`
	SolicitadoPor *string    `db:"solicitado_por"`
	CreadoEn      time.Time  `db:"creado_en"`
	EnviadoEn     *time.Time `db:"enviado_en"`
}

// MinutosEnvioColgado: un envio ENVIANDO mas viejo que esto se considera caido (el Lambda se corto) y se puede
// reintentar. Es mayor que el tiempo maximo de una invocacion.
const MinutosEnvioColgado = 5

// EstadoReclamo dice que paso al intentar reservar un envio automatico.
type EstadoReclamo int

const (
	// ReclamoOtorgado: el envio quedo reservado para quien lo pidio.
	ReclamoOtorgado EstadoReclamo = iota
	// ReclamoYaEnviado: ya se envio; no hace falta reintentar.
	ReclamoYaEnviado
	// ReclamoEnCurso: otro proceso lo esta enviando; hay que reintentar mas tarde por si ese proceso se corta.
	ReclamoEnCurso
)

// ReclamarAutomatico reserva el envio automatico de un reporte. Si no lo otorga, dice si es porque ya se envio (y no
// se fuerza) o porque otro proceso lo esta enviando. Dos ejecuciones simultaneas nunca envian el mismo reporte dos veces.
func (r *ReportesEnviadosRepo) ReclamarAutomatico(tipo string, desde, hasta time.Time, destinatario string, forzar bool) (int, EstadoReclamo, error) {
	var id int
	err := r.db.Get(&id, fmt.Sprintf(`
		INSERT INTO reportes_enviados (tipo, desde, hasta, origen, estado, destinatario)
		VALUES ($1, $2, $3, 'AUTOMATICO', 'ENVIANDO', $4)
		ON CONFLICT (tipo, desde) WHERE origen = 'AUTOMATICO'
		DO UPDATE SET estado = 'ENVIANDO', intentos = reportes_enviados.intentos + 1, error = NULL,
		              destinatario = EXCLUDED.destinatario, hasta = EXCLUDED.hasta, actualizado_en = NOW()
		WHERE reportes_enviados.estado = 'ERROR'
		   OR (reportes_enviados.estado = 'ENVIANDO' AND reportes_enviados.actualizado_en < NOW() - INTERVAL '%d minutes')
		   OR ($5 AND reportes_enviados.estado = 'ENVIADO')
		RETURNING id`, MinutosEnvioColgado), tipo, desde, hasta, destinatario, forzar)
	if errors.Is(err, sql.ErrNoRows) {
		var estado string
		if err := r.db.Get(&estado, `SELECT estado FROM reportes_enviados WHERE tipo = $1 AND desde = $2 AND origen = 'AUTOMATICO'`, tipo, desde); err != nil {
			return 0, ReclamoEnCurso, fmt.Errorf("no se pudo leer el estado del envio: %w", err)
		}
		if estado == "ENVIADO" {
			return 0, ReclamoYaEnviado, nil
		}
		return 0, ReclamoEnCurso, nil
	}
	if err != nil {
		return 0, ReclamoEnCurso, fmt.Errorf("no se pudo registrar el envio del reporte: %w", err)
	}
	return id, ReclamoOtorgado, nil
}

// RegistrarManual crea el registro de un envio pedido desde el panel.
func (r *ReportesEnviadosRepo) RegistrarManual(tipo string, desde, hasta time.Time, destinatario string, solicitadoPor *string) (int, error) {
	var id int
	if err := r.db.Get(&id, `
		INSERT INTO reportes_enviados (tipo, desde, hasta, origen, estado, destinatario, solicitado_por)
		VALUES ($1, $2, $3, 'MANUAL', 'ENVIANDO', $4, $5)
		RETURNING id`, tipo, desde, hasta, destinatario, solicitadoPor); err != nil {
		return 0, fmt.Errorf("no se pudo registrar el envio del reporte: %w", err)
	}
	return id, nil
}

// MarcarEnviado cierra un envio exitoso.
func (r *ReportesEnviadosRepo) MarcarEnviado(id int) error {
	if _, err := r.db.Exec(`
		UPDATE reportes_enviados SET estado = 'ENVIADO', error = NULL, enviado_en = NOW(), actualizado_en = NOW()
		WHERE id = $1`, id); err != nil {
		return fmt.Errorf("no se pudo marcar el envio como enviado: %w", err)
	}
	return nil
}

// MarcarError cierra un envio fallido con su motivo.
func (r *ReportesEnviadosRepo) MarcarError(id int, motivo string) error {
	if _, err := r.db.Exec(`
		UPDATE reportes_enviados SET estado = 'ERROR', error = $2, actualizado_en = NOW()
		WHERE id = $1`, id, motivo); err != nil {
		return fmt.Errorf("no se pudo marcar el envio con error: %w", err)
	}
	return nil
}

// FiltroEnvios filtra y pagina el historial (del mas reciente al mas antiguo).
type FiltroEnvios struct {
	// Tipo "" = todos.
	Tipo string
	// PageLimit es el tamano de pagina mas una fila extra (0 = sin paginacion).
	PageLimit int
	Offset    int
}

func (f FiltroEnvios) where() (string, []interface{}) {
	if f.Tipo == "" {
		return "", nil
	}
	return " WHERE tipo = $1", []interface{}{f.Tipo}
}

// Listar devuelve una pagina del historial.
func (r *ReportesEnviadosRepo) Listar(f FiltroEnvios) ([]EnvioReporteFila, error) {
	where, args := f.where()
	pagina := ""
	if f.PageLimit > 0 {
		args = append(args, f.PageLimit, f.Offset)
		pagina = fmt.Sprintf(" LIMIT $%d OFFSET $%d", len(args)-1, len(args))
	}
	out := []EnvioReporteFila{}
	if err := r.db.Select(&out, `
		SELECT id, tipo, desde, hasta, origen, estado, destinatario, intentos, error, solicitado_por, creado_en, enviado_en
		FROM reportes_enviados`+where+`
		ORDER BY creado_en DESC, id DESC`+pagina, args...); err != nil {
		return nil, fmt.Errorf("no se pudo leer el historial de envios: %w", err)
	}
	return out, nil
}

// Contar devuelve cuantos envios hay con el filtro.
func (r *ReportesEnviadosRepo) Contar(f FiltroEnvios) (int, error) {
	where, args := f.where()
	var n int
	if err := r.db.Get(&n, `SELECT COUNT(*) FROM reportes_enviados`+where, args...); err != nil {
		return 0, fmt.Errorf("no se pudo contar el historial de envios: %w", err)
	}
	return n, nil
}
