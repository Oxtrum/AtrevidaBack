-- Un ajuste sin la marca no cabe en la lista de metodos y contaria como ingreso: se eliminan antes de volver atras.
-- Los cobros que cubrio se anulan igual que al anular cualquier pago (la fila se conserva con su motivo).
UPDATE pago_aplicaciones SET anulado = TRUE, motivo_anulacion = 'Ajuste de saldo eliminado', anulado_en = NOW()
WHERE anulado = FALSE AND pago_id IN (SELECT id FROM pagos WHERE es_ajuste = TRUE);

DELETE FROM pagos WHERE es_ajuste = TRUE;

ALTER TABLE pagos
    DROP CONSTRAINT IF EXISTS chk_pagos_ajuste_motivo,
    DROP CONSTRAINT IF EXISTS chk_pagos_ajuste_tipo,
    DROP CONSTRAINT IF EXISTS chk_pagos_ajuste_es_abono;

ALTER TABLE pagos DROP CONSTRAINT IF EXISTS chk_pagos_tipo_pago;
ALTER TABLE pagos
    ADD CONSTRAINT chk_pagos_tipo_pago
        CHECK (tipo_pago IN ('efectivo', 'tarjeta', 'qr', 'transferencia'));

ALTER TABLE pagos
    DROP COLUMN IF EXISTS motivo_ajuste,
    DROP COLUMN IF EXISTS es_ajuste;
