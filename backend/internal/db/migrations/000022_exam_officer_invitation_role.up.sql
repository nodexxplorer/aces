ALTER TABLE access_invitations DROP CONSTRAINT IF EXISTS access_invitations_role_check;
ALTER TABLE access_invitations ADD CONSTRAINT access_invitations_role_check CHECK (role IN ('lecturer', 'delegated_admin', 'hod', 'exam_officer'));
