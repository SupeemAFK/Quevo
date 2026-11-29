DROP INDEX IF EXISTS services_branch_name_unique;

DELETE FROM branch_managers;
DELETE FROM sessions WHERE user_id IN (SELECT id FROM users WHERE role = 'BRANCH_MANAGER');
DELETE FROM users WHERE role = 'BRANCH_MANAGER';

DROP TABLE IF EXISTS branch_managers;

ALTER TABLE users DROP CONSTRAINT users_role_check;
ALTER TABLE users ADD CONSTRAINT users_role_check CHECK (role IN ('CUSTOMER', 'OPERATOR'));
