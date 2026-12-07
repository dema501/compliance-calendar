-- Provision isolated databases on the shared PostgreSQL instance:
--   1. compliance (schema: compliance) -> Participant Compliance Calendar app data (tables managed by golang-migrate)
--   2. kratos                          -> Ory Kratos identities and browser sessions
--   3. keto                            -> Ory Keto Zanzibar ReBAC relation tuples

CREATE DATABASE compliance;
CREATE DATABASE kratos;
CREATE DATABASE keto;

\connect compliance

CREATE SCHEMA IF NOT EXISTS compliance;
