-- Un ajuste sin la marca contaria como ingreso: se anulan antes de quitar la columna.
UPDATE pagos SET activo = FALSE WHERE es_ajuste = TRUE;

ALTER TABLE pagos
    DROP CONSTRAINT IF EXISTS chk_pagos_ajuste_motivo,
    DROP CONSTRAINT IF EXISTS chk_pagos_ajuste_es_abono;

ALTER TABLE pagos
    DROP COLUMN IF EXISTS motivo_ajuste,
    DROP COLUMN IF EXISTS es_ajuste;
