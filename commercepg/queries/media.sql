-- name: MediaReadUploadCapacity :one
SELECT ((SELECT count(*) FROM product_images pi WHERE pi.shop_id=sqlc.arg(shop_id) AND pi.product_id=sqlc.arg(product_id))+(SELECT count(*) FROM media_uploads mu WHERE mu.shop_id=sqlc.arg(shop_id) AND mu.product_id=sqlc.arg(product_id) AND mu.status IN ('pending','uploaded') AND mu.expires_at>now()))::bigint AS image_count,COALESCE((SELECT sum(mo.size_bytes) FROM media_objects mo WHERE mo.shop_id=sqlc.arg(shop_id) AND mo.purpose IN ('product','site_content_image')),0)::numeric AS used_bytes;

-- name: MediaCreateUpload :exec
INSERT INTO media_uploads(id,shop_id,product_id,token_hash,expires_at) VALUES(sqlc.arg(upload_id),sqlc.arg(shop_id),sqlc.arg(product_id),sqlc.arg(token_hash),sqlc.arg(expires_at));

-- name: MediaReadUpload :one
SELECT shop_id::text,product_id::text,token_hash,status,expires_at FROM media_uploads WHERE id::text=sqlc.arg(upload_id);

-- name: MediaLockUpload :one
SELECT status,expires_at FROM media_uploads WHERE id::text=sqlc.arg(upload_id) FOR UPDATE;

-- name: MediaReadUsedBytes :one
SELECT COALESCE(sum(size_bytes),0)::numeric AS used_bytes FROM media_objects WHERE shop_id=sqlc.arg(shop_id) AND purpose IN ('product','site_content_image');

-- name: MediaCreateS3Object :exec
INSERT INTO media_objects(id,shop_id,provider,bucket,object_key,sha256,content_type,size_bytes,width,height) VALUES(sqlc.arg(media_id),sqlc.arg(shop_id),'s3',sqlc.arg(bucket),sqlc.arg(object_key),sqlc.arg(sha256),'image/jpeg',sqlc.arg(size_bytes),sqlc.arg(width),sqlc.arg(height));

-- name: MediaMarkUploaded :exec
UPDATE media_uploads SET status='uploaded',media_object_id=sqlc.arg(media_id),expires_at=created_at+interval '24 hours' WHERE id::text=sqlc.arg(upload_id);

-- name: MediaLockAttachUpload :one
SELECT status,media_object_id,expires_at FROM media_uploads WHERE id::text=sqlc.arg(upload_id) AND shop_id=sqlc.arg(shop_id) AND product_id::text=sqlc.arg(product_id) FOR UPDATE;

-- name: MediaGetAttachedImage :one
SELECT p.id::text,p.position,m.width,m.height,m.size_bytes FROM product_images p JOIN media_objects m ON m.id=p.media_object_id WHERE p.media_object_id=sqlc.narg(media_id);

-- name: MediaReadImagePosition :one
SELECT count(*) AS image_count,(COALESCE(max(position),-1)+1)::int AS position FROM product_images WHERE shop_id=sqlc.arg(shop_id) AND product_id::text=sqlc.arg(product_id);

-- name: MediaAttachImage :exec
INSERT INTO product_images(id,shop_id,product_id,media_object_id,position) VALUES(sqlc.arg(image_id),sqlc.arg(shop_id),sqlc.arg(product_id),sqlc.arg(media_id),sqlc.arg(position));

-- name: MediaMarkAttached :exec
UPDATE media_uploads SET status='attached' WHERE id::text=sqlc.arg(upload_id);

-- name: MediaReadDimensions :one
SELECT width,height,size_bytes FROM media_objects WHERE id=sqlc.arg(media_id);

-- name: MediaDeleteImage :one
DELETE FROM product_images WHERE shop_id=sqlc.arg(shop_id) AND product_id::text=sqlc.arg(product_id) AND id::text=sqlc.arg(image_id) RETURNING media_object_id::text;

-- name: MediaDeleteUploadsForObject :exec
DELETE FROM media_uploads WHERE media_object_id=sqlc.arg(media_id);

-- name: MediaDeleteObject :exec
DELETE FROM media_objects WHERE id=sqlc.arg(media_id);

-- name: MediaReadImage :one
SELECT p.shop_id::text,p.product_id::text,pr.status,m.bytes,m.provider,m.bucket,m.object_key,m.sha256,m.size_bytes FROM product_images p JOIN media_objects m ON m.shop_id=p.shop_id AND m.id=p.media_object_id JOIN products pr ON pr.shop_id=p.shop_id AND pr.id=p.product_id WHERE p.id::text=sqlc.arg(image_id);

-- name: SetImageAlt :execrows
UPDATE product_images SET alt_text=sqlc.arg(alt_text)
WHERE shop_id=sqlc.arg(shop_id) AND product_id::text=sqlc.arg(product_id)
  AND id::text=sqlc.arg(image_id) AND alt_text=sqlc.arg(expected);

-- name: MoveCoverFirst :execrows
WITH ranked AS (
  SELECT i.id, bool_or(i.id::text=sqlc.arg(image_id)) OVER () AS found, row_number() OVER (ORDER BY (i.id::text=sqlc.arg(image_id)) DESC,i.position,i.id) AS ordinal
  FROM product_images i
  WHERE i.shop_id=sqlc.arg(shop_id) AND i.product_id::text=sqlc.arg(product_id)
)
UPDATE product_images AS photo SET position=(ranked.ordinal-1)::int
FROM ranked WHERE photo.id=ranked.id
  AND ranked.found;

-- name: MediaDeleteExpiredUploads :many
DELETE FROM media_uploads WHERE id IN (SELECT id FROM media_uploads WHERE status<>'attached' AND expires_at<now() ORDER BY expires_at LIMIT 100 FOR UPDATE SKIP LOCKED) RETURNING media_object_id;
