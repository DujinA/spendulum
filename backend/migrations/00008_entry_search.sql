-- unaccent lets entry search ignore diacritics. It is a trusted extension, so the database owner creates it without superuser.

-- +goose Up
CREATE EXTENSION IF NOT EXISTS unaccent;
