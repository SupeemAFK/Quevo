ALTER TABLE users DROP CONSTRAINT IF EXISTS users_role_check;
ALTER TABLE users ADD CONSTRAINT users_role_check CHECK (role IN ('CUSTOMER', 'OPERATOR', 'BRANCH_MANAGER'));

CREATE TABLE IF NOT EXISTS branch_managers (
    branch_id UUID NOT NULL REFERENCES branches(id) ON DELETE RESTRICT,
    manager_id UUID NOT NULL REFERENCES users(id) ON DELETE RESTRICT,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (branch_id, manager_id)
);

CREATE INDEX IF NOT EXISTS branch_managers_manager_id_idx ON branch_managers (manager_id);

CREATE UNIQUE INDEX IF NOT EXISTS services_branch_name_unique ON services (branch_id, lower(trim(name)));
