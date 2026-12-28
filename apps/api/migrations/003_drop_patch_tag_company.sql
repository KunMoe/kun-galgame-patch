-- +goose Up
-- +goose StatementBegin
-- 003: Drop patch_tag / patch_company and their association tables (D11)
--
-- Background: see D11 in docs/proj/next-fiber/09-risks-and-decisions.md.
-- Patches no longer maintain tag/company metadata locally; everything moves to
-- the Galgame Wiki Service's tag / official (joined via patch.vndb_id).

-- Drop association tables first (their FKs point at the main tables)
DROP TABLE IF EXISTS patch_tag_relation     CASCADE;
DROP TABLE IF EXISTS patch_company_relation CASCADE;

-- Then drop the main tables
DROP TABLE IF EXISTS patch_tag     CASCADE;
DROP TABLE IF EXISTS patch_company CASCADE;

DO $$
DECLARE
    remaining INT;
BEGIN
    SELECT COUNT(*) INTO remaining
    FROM information_schema.tables
    WHERE table_schema = 'public'
      AND table_name IN ('patch_tag', 'patch_tag_relation', 'patch_company', 'patch_company_relation');
    IF remaining > 0 THEN
        RAISE EXCEPTION '% tag/company tables still not dropped', remaining;
    END IF;
    RAISE NOTICE 'OK: all 4 tag/company tables dropped successfully';
END $$;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
-- 003 DOWN: Recreate the patch_tag / patch_company table structure (no data)
--
-- Warning: like 001, this is a one-way migration. Data has moved to the
-- Galgame Wiki; this down script is only for emergency schema rollback.

CREATE TABLE IF NOT EXISTS patch_tag (
    id                  SERIAL PRIMARY KEY,
    name                VARCHAR(107) NOT NULL,
    provider            VARCHAR(31) NOT NULL DEFAULT '',
    name_en_us          VARCHAR(107) NOT NULL DEFAULT '',
    introduction_zh_cn  VARCHAR(10007) NOT NULL DEFAULT '',
    introduction_ja_jp  VARCHAR(10007) NOT NULL DEFAULT '',
    introduction_en_us  VARCHAR(10007) NOT NULL DEFAULT '',
    count               INT NOT NULL DEFAULT 0,
    alias               JSONB NOT NULL DEFAULT '[]',
    category            TEXT NOT NULL DEFAULT 'sexual',
    created             TIMESTAMP NOT NULL DEFAULT NOW(),
    updated             TIMESTAMP NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS patch_tag_relation (
    id            SERIAL PRIMARY KEY,
    patch_id      INT NOT NULL REFERENCES patch(id) ON DELETE CASCADE,
    tag_id        INT NOT NULL REFERENCES patch_tag(id) ON DELETE CASCADE,
    spoiler_level INT NOT NULL DEFAULT 0,
    created       TIMESTAMP NOT NULL DEFAULT NOW(),
    updated       TIMESTAMP NOT NULL DEFAULT NOW(),
    UNIQUE (patch_id, tag_id)
);

CREATE TABLE IF NOT EXISTS patch_company (
    id                  SERIAL PRIMARY KEY,
    name                VARCHAR(107) NOT NULL,
    logo                VARCHAR(1007) NOT NULL DEFAULT '',
    introduction        VARCHAR(10007) NOT NULL DEFAULT '',
    introduction_zh_cn  VARCHAR(10007) NOT NULL DEFAULT '',
    introduction_ja_jp  VARCHAR(10007) NOT NULL DEFAULT '',
    introduction_en_us  VARCHAR(10007) NOT NULL DEFAULT '',
    count               INT NOT NULL DEFAULT 0,
    primary_language    JSONB NOT NULL DEFAULT '[]',
    official_website    JSONB NOT NULL DEFAULT '[]',
    parent_brand        JSONB NOT NULL DEFAULT '[]',
    alias               JSONB NOT NULL DEFAULT '[]',
    created             TIMESTAMP NOT NULL DEFAULT NOW(),
    updated             TIMESTAMP NOT NULL DEFAULT NOW()
);

CREATE TABLE IF NOT EXISTS patch_company_relation (
    id         SERIAL PRIMARY KEY,
    patch_id   INT NOT NULL REFERENCES patch(id) ON DELETE CASCADE,
    company_id INT NOT NULL REFERENCES patch_company(id) ON DELETE CASCADE,
    created    TIMESTAMP NOT NULL DEFAULT NOW(),
    updated    TIMESTAMP NOT NULL DEFAULT NOW(),
    UNIQUE (patch_id, company_id)
);
-- +goose StatementEnd
