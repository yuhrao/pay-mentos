UPDATE users SET roles = array_remove(roles, 'admin');
ALTER TABLE users DROP CONSTRAINT users_roles_check;
ALTER TABLE users ADD CONSTRAINT users_roles_check
  CHECK (roles <@ ARRAY['reviewer']);
