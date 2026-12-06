-- Provision isolated databases on the shared PostgreSQL instance:
--   1. compliance (schema: compliance) -> Participant Compliance Calendar app data (tables managed by golang-migrate)
--   2. zitadel                         -> ZITADEL OIDC/Passkey identity provider (manages its own schemas)
--   3. openfga                         -> OpenFGA authorization tuples (when using Postgres datastore)

CREATE DATABASE compliance;
CREATE DATABASE zitadel;
CREATE DATABASE openfga;

\connect compliance

CREATE SCHEMA IF NOT EXISTS compliance;
