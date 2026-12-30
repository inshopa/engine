ALTER TABLE dashboard_links ADD COLUMN storefront boolean NOT NULL DEFAULT false;
ALTER TABLE sessions ADD COLUMN storefront_link text REFERENCES dashboard_links(id),
 ADD COLUMN storefront_host text,
 ADD CONSTRAINT session_origin CHECK ((storefront_link IS NULL) = (storefront_host IS NULL));
