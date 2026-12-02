package pgsql

import (
	"fmt"
	"strings"

	"github.com/jmoiron/sqlx"
)

// AlertasStockRepo recuerda que items (por local) con bajo stock ya se avisaron, para no repetir el aviso.
type AlertasStockRepo struct {
	db *sqlx.DB
}

func NewAlertasStockRepo(db *sqlx.DB) *AlertasStockRepo { return &AlertasStockRepo{db: db} }

// ParStock identifica un item en un local.
type ParStock struct {
	ItemID  int `db:"item_id"`
	LocalID int `db:"local_id"`
}

// valoresPares arma "($1::int,$2::int),($3::int,$4::int)..." y sus argumentos. Solo lleva enteros.
func valoresPares(pares []ParStock) (string, []interface{}) {
	filas := make([]string, len(pares))
	args := make([]interface{}, 0, len(pares)*2)
	for i, p := range pares {
		filas[i] = fmt.Sprintf("($%d::int,$%d::int)", i*2+1, i*2+2)
		args = append(args, p.ItemID, p.LocalID)
	}
	return strings.Join(filas, ","), args
}

// Reclamar recibe lo que hoy esta en o bajo el minimo y, en una sola transaccion:
//  1. olvida los pares ya avisados que se repusieron (no estan en bajos), para que avisen de nuevo si vuelven a bajar;
//  2. marca como avisados los de bajos que aun no lo estaban y los devuelve.
//
// Dos ejecuciones simultaneas nunca reciben el mismo par como nuevo: la clave primaria lo reserva a una sola.
func (r *AlertasStockRepo) Reclamar(bajos []ParStock) ([]ParStock, error) {
	tx, err := r.db.Beginx()
	if err != nil {
		return nil, fmt.Errorf("error al iniciar la revision de bajo stock: %w", err)
	}
	defer tx.Rollback()

	if len(bajos) == 0 {
		if _, err := tx.Exec(`DELETE FROM alertas_stock_notificadas`); err != nil {
			return nil, fmt.Errorf("error al limpiar alertas de stock notificadas: %w", err)
		}
		return nil, tx.Commit()
	}

	valores, args := valoresPares(bajos)
	if _, err := tx.Exec(`
		DELETE FROM alertas_stock_notificadas n
		WHERE NOT EXISTS (SELECT 1 FROM (VALUES `+valores+`) AS v(item_id, local_id)
		                  WHERE v.item_id = n.item_id AND v.local_id = n.local_id)`, args...); err != nil {
		return nil, fmt.Errorf("error al reponer alertas de stock notificadas: %w", err)
	}
	nuevos := []ParStock{}
	if err := tx.Select(&nuevos, `
		INSERT INTO alertas_stock_notificadas (item_id, local_id)
		SELECT v.item_id, v.local_id FROM (VALUES `+valores+`) AS v(item_id, local_id)
		ON CONFLICT (item_id, local_id) DO NOTHING
		RETURNING item_id, local_id`, args...); err != nil {
		return nil, fmt.Errorf("error al registrar alertas de stock notificadas: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("error al confirmar la revision de bajo stock: %w", err)
	}
	return nuevos, nil
}

// Liberar deshace la marca de avisado de estos pares (el correo no salio): el proximo intento los vuelve a avisar.
func (r *AlertasStockRepo) Liberar(pares []ParStock) error {
	if len(pares) == 0 {
		return nil
	}
	valores, args := valoresPares(pares)
	if _, err := r.db.Exec(`
		DELETE FROM alertas_stock_notificadas n
		USING (VALUES `+valores+`) AS v(item_id, local_id)
		WHERE v.item_id = n.item_id AND v.local_id = n.local_id`, args...); err != nil {
		return fmt.Errorf("error al liberar alertas de stock notificadas: %w", err)
	}
	return nil
}
