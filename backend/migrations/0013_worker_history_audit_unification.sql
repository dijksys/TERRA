-- audit_events es la única fuente de verdad del historial de trabajadores.
-- Reconciliar organization_history uno a uno con los eventos existentes,
-- enriquecer sus snapshots y conservar los registros legacy sin duplicarlos.

CREATE INDEX IF NOT EXISTS audit_events_target_created_idx
    ON audit_events (target_type, target_id, created_at DESC, id DESC);

-- Solo se acepta un emparejamiento determinista por trabajador, actor, acción,
-- asignación posterior y proximidad temporal. Si una fila o un evento admite más
-- de un candidato, la migración falla en lugar de asignar snapshots arbitrarios.
CREATE TEMP TABLE migration_history_candidates ON COMMIT DROP AS
SELECT h.id AS history_id, a.id AS event_id
FROM organization_history h
JOIN audit_events a
  ON a.target_type = 'user'
 AND a.target_id = h.user_id::text
 AND a.action IN ('admin.user.updated', 'user.profile.updated')
 AND a.actor_user_id IS NOT DISTINCT FROM h.actor_user_id
 AND a.created_at >= h.created_at - interval '5 seconds'
 AND a.created_at <= h.created_at + interval '5 minutes'
 AND (a.metadata_json->>'area_id') IS NOT DISTINCT FROM (h.area_id::text)
 AND (a.metadata_json->>'position_id') IS NOT DISTINCT FROM (h.position_id::text)
 AND (a.action <> 'admin.user.updated' OR a.metadata_json->>'kind' = 'worker');

DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM migration_history_candidates GROUP BY history_id HAVING count(*) > 1) THEN
        RAISE EXCEPTION 'Correspondencia histórica ambigua: una fila coincide con varios eventos.';
    END IF;
    IF EXISTS (SELECT 1 FROM migration_history_candidates GROUP BY event_id HAVING count(*) > 1) THEN
        RAISE EXCEPTION 'Correspondencia histórica ambigua: un evento coincide con varias filas.';
    END IF;
END;
$$;

CREATE TEMP TABLE migration_history_matches ON COMMIT DROP AS
SELECT history_id, event_id FROM migration_history_candidates;

-- Enriquecer el evento ya existente con el formato completo antes/después.
UPDATE audit_events a
SET metadata_json = a.metadata_json || jsonb_build_object(
    'kind', CASE WHEN EXISTS (
        SELECT 1 FROM user_roles ur JOIN system_roles sr ON sr.id = ur.role_id
        WHERE ur.user_id = h.user_id AND sr.key = 'user'
    ) AND NOT EXISTS (
        SELECT 1 FROM user_roles xr JOIN system_roles xsr ON xsr.id = xr.role_id
        WHERE xr.user_id = h.user_id AND xsr.key <> 'user'
    ) THEN 'worker' ELSE 'administrative' END,
    'changed_fields', to_jsonb(array_remove(ARRAY[
        CASE WHEN h.previous_area_id IS DISTINCT FROM h.area_id THEN 'area'::text END,
        CASE WHEN h.previous_position_id IS DISTINCT FROM h.position_id THEN 'position'::text END,
        CASE WHEN a.metadata_json ? 'previous_status'
                  AND (a.metadata_json->>'previous_status') IS DISTINCT FROM (a.metadata_json->>'status')
             THEN 'status'::text END
    ], NULL)),
    'before', jsonb_build_object(
        'status', CASE WHEN a.metadata_json ? 'previous_status'
                       THEN to_jsonb(a.metadata_json->>'previous_status') ELSE 'null'::jsonb END,
        'area', CASE WHEN h.previous_area_id IS NULL THEN 'null'::jsonb ELSE jsonb_build_object(
            'id', h.previous_area_id, 'name', h.previous_area_name_snapshot) END,
        'position', CASE WHEN h.previous_position_id IS NULL THEN 'null'::jsonb ELSE jsonb_build_object(
            'id', h.previous_position_id, 'name', h.previous_position_name_snapshot) END
    ),
    'after', jsonb_build_object(
        'status', CASE WHEN a.metadata_json ? 'status'
                       THEN to_jsonb(a.metadata_json->>'status') ELSE 'null'::jsonb END,
        'area', CASE WHEN h.area_id IS NULL THEN 'null'::jsonb ELSE jsonb_build_object(
            'id', h.area_id, 'name', h.area_name_snapshot) END,
        'position', CASE WHEN h.position_id IS NULL THEN 'null'::jsonb ELSE jsonb_build_object(
            'id', h.position_id, 'name', h.position_name_snapshot) END
    ),
    'result', 'applied',
    'origin', 'organization_history',
    'legacy_organization_history_id', h.id
)
FROM organization_history h
JOIN migration_history_matches m ON m.history_id = h.id
WHERE a.id = m.event_id;

-- Los registros sin evento asociado se conservan como acontecimientos históricos.
-- No se inventa una transición de estado que organization_history no almacenaba.
INSERT INTO audit_events (actor_user_id, action, target_type, target_id, metadata_json, created_at)
SELECT h.actor_user_id,
    CASE WHEN EXISTS (
        SELECT 1 FROM user_roles ur JOIN system_roles sr ON sr.id = ur.role_id
        WHERE ur.user_id = h.user_id AND sr.key = 'user'
    ) AND NOT EXISTS (
        SELECT 1 FROM user_roles xr JOIN system_roles xsr ON xsr.id = xr.role_id
        WHERE xr.user_id = h.user_id AND xsr.key <> 'user'
    ) THEN 'worker.history.imported' ELSE 'admin.account.history.imported' END,
    'user', h.user_id::text,
    jsonb_build_object(
        'kind', CASE WHEN EXISTS (
            SELECT 1 FROM user_roles ur JOIN system_roles sr ON sr.id = ur.role_id
            WHERE ur.user_id = h.user_id AND sr.key = 'user'
        ) AND NOT EXISTS (
            SELECT 1 FROM user_roles xr JOIN system_roles xsr ON xsr.id = xr.role_id
            WHERE xr.user_id = h.user_id AND xsr.key <> 'user'
        ) THEN 'worker' ELSE 'administrative' END,
        'changed_fields', to_jsonb(array_remove(ARRAY[
            CASE WHEN h.previous_area_id IS DISTINCT FROM h.area_id THEN 'area'::text END,
            CASE WHEN h.previous_position_id IS DISTINCT FROM h.position_id THEN 'position'::text END
        ], NULL)),
        'before', jsonb_build_object(
            'area', CASE WHEN h.previous_area_id IS NULL THEN 'null'::jsonb ELSE jsonb_build_object(
                'id', h.previous_area_id, 'name', h.previous_area_name_snapshot) END,
            'position', CASE WHEN h.previous_position_id IS NULL THEN 'null'::jsonb ELSE jsonb_build_object(
                'id', h.previous_position_id, 'name', h.previous_position_name_snapshot) END
        ),
        'after', jsonb_build_object(
            'area', CASE WHEN h.area_id IS NULL THEN 'null'::jsonb ELSE jsonb_build_object(
                'id', h.area_id, 'name', h.area_name_snapshot) END,
            'position', CASE WHEN h.position_id IS NULL THEN 'null'::jsonb ELSE jsonb_build_object(
                'id', h.position_id, 'name', h.position_name_snapshot) END
        ),
        'result', 'applied',
        'origin', 'organization_history',
        'legacy_organization_history_id', h.id
    ),
    h.created_at
FROM organization_history h
WHERE NOT EXISTS (
    SELECT 1 FROM migration_history_matches m WHERE m.history_id = h.id
);

-- Verificación de integridad antes de retirar la tabla: cada fila original
-- debe tener exactamente un evento enlazado, sin pérdidas ni duplicaciones.
DO $$
DECLARE
    original_count integer;
    linked_count integer;
BEGIN
    SELECT count(*) INTO original_count FROM organization_history;
    SELECT count(DISTINCT (metadata_json->>'legacy_organization_history_id'))
      INTO linked_count
      FROM audit_events
     WHERE metadata_json->>'origin' = 'organization_history';
    IF linked_count <> original_count THEN
        RAISE EXCEPTION 'Traspaso incompleto de organization_history: originales=% enlazados=%',
            original_count, linked_count;
    END IF;
END;
$$;

DROP TABLE organization_history;
