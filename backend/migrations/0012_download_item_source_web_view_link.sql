-- Conserva el enlace original de Google Drive por elemento y trabajo.
-- El backfill usa el último metadato sincronizado en drive_nodes: no reconstruye
-- el valor histórico exacto si el enlace cambió después del escaneo original.
ALTER TABLE download_items ADD COLUMN source_web_view_link text;

UPDATE download_items di
SET source_web_view_link = dn.web_view_link
FROM drive_nodes dn
WHERE dn.id = di.drive_node_id
  AND dn.web_view_link IS NOT NULL
  AND btrim(dn.web_view_link) <> '';
