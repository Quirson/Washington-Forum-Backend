-- ============================================
-- INSERIR TODAS AS ROLES DO SEU DISCORD
-- Baseado na lista que você forneceu
-- ============================================

-- NOTA: discord_role_id é o ID REAL do role no Discord
-- Por enquanto usamos names, depois você sincroniza com IDs reais

INSERT INTO discord_roles (name, display_name, priority, color, is_staff) VALUES
-- Staff Hierarchy (prioridade alta = mais poder)
('Founder', 'Founder', 1000, '#FF0000', true),
('End of the line', 'End of the line', 950, '#FF4500', true),
('Server Manager', 'Server Manager', 900, '#FF8C00', true),
('Management Team', 'Management Team', 850, '#FFA500', true),
('Head of Staff', 'Head of Staff', 800, '#FFD700', true),
('Assistant Head Of Staff', 'Assistant Head Of Staff', 750, '#FFFF00', true),
('Supervisor', 'Supervisor', 700, '#ADFF2F', true),
('Staff of the Month', 'Staff of the Month', 650, '#7FFF00', true),
('Content Manager', 'Content Manager', 600, '#00FF00', true),
('WCRP | Developer', 'WCRP | Developer', 550, '#00FA9A', true),
('WCRP | Scripter', 'WCRP | Scripter', 540, '#3CB371', true),
('WCRP | Mapper', 'WCRP | Mapper', 530, '#2E8B57', true),
('Senior Administrator', 'Senior Administrator', 500, '#228B22', true),
('Factions Organizer', 'Factions Organizer', 480, '#32CD32', true),
('Ticket Manager', 'Ticket Manager', 470, '#98FB98', true),
('Event Manager', 'Event Manager', 460, '#90EE90', true),
('Adminstrator', 'Administrator', 450, '#00FF7F', true),
('Moderator', 'Moderator', 400, '#7CFC00', true),
('Senior Helper', 'Senior Helper', 350, '#00CED1', true),
('Junior Helper', 'Junior Helper', 300, '#20B2AA', true),
('Discord Helper', 'Discord Helper', 250, '#5F9EA0', true),

-- STAFF General
('STAFF | WCRP', 'STAFF | WCRP', 200, '#4682B4', true),

-- Special Roles
('ProBot ✨', 'ProBot ✨', 150, '#9370DB', false),
('Content Creator', 'Content Creator', 100, '#FF69B4', false),
('Donator', 'Donator', 90, '#FF1493', false),
('VIP', 'VIP', 80, '#DB7093', false),
('Important Personnel', 'Important Personnel', 70, '#C71585', false),
('Server Booster', 'Server Booster', 60, '#DA70D6', false),

-- Faction Leaders
('Legal Leader', 'Legal Leader', 200, '#0000FF', false),
('Illegal Leader', 'Illegal Leader', 200, '#8B0000', false),

-- Player Ranks
('Veteran Player', 'Veteran Player', 50, '#DAA520', false),
('Honorable Former Staff Member', 'Honorable Former Staff', 45, '#B8860B', false),
('Former Staff Member', 'Former Staff', 40, '#CD853F', false),
('Yapper Monkey', 'Yapper Monkey', 35, '#DEB887', false),
('WCRP Ticket', 'WCRP Ticket', 30, '#F4A460', false),

-- Government Factions
('White House', 'White House', 300, '#FFFFFF', false),
('FBI', 'FBI', 290, '#0000FF', false),
('SAPD', 'SAPD', 280, '#1E90FF', false),
('Human Resources', 'Human Resources', 270, '#6495ED', false),
('Internal and External Affairs', 'Internal/External Affairs', 260, '#4169E1', false),
('Army', 'Army', 250, '#008000', false),
('SAMD', 'SAMD', 240, '#FF0000', false),
('Radio Center', 'Radio Center', 230, '#FFA500', false),

-- Illegal Factions
('Grove', 'Grove Street', 100, '#00FF00', false),
('Ballas', 'Ballas', 100, '#800080', false),
('Vagos', 'Vagos', 100, '#FFFF00', false),
('Aztecas', 'Aztecas', 100, '#FFD700', false),
('Rifa', 'Rifa', 100, '#FF4500', false),
('The Yakuza', 'The Yakuza', 100, '#000000', false),
('Russian Mafia', 'Russian Mafia', 100, '#FF0000', false),
('Italian Mafia', 'Italian Mafia', 100, '#008000', false),
('Terrorist', 'Terrorist', 100, '#8B0000', false),

-- Community Roles
('Roleplayer', 'Roleplayer', 20, '#40E0D0', false),
('Verfied', 'Verified', 15, '#00FF00', false),
('Guest', 'Guest', 10, '#808080', false),
('Unverified', 'Unverified', 5, '#A9A9A9', false),
('Faction Applicants', 'Faction Applicant', 3, '#D3D3D3', false),
('Privileges Revoked[B]', 'Privileges Revoked', 0, '#696969', false),

-- Level-based Roles
('[Lvl 50] Honorary Member', 'Lvl 50 Honorary', 25, '#FFD700', false),
('[Lvl 40] Legend', 'Lvl 40 Legend', 23, '#C0C0C0', false),
('[Lvl 30] Elite Member', 'Lvl 30 Elite', 21, '#CD7F32', false);

-- ============================================
-- ATRIBUIR PERMISSÕES ÀS ROLES
-- ============================================

-- Founder tem TODAS as permissões
INSERT INTO role_permissions (role_id, permission_id, is_granted, can_delegate)
SELECT 
    dr.id, 
    p.id, 
    true, 
    true
FROM discord_roles dr, permissions p
WHERE dr.name = 'Founder';

-- Server Manager tem quase tudo
INSERT INTO role_permissions (role_id, permission_id, is_granted, can_delegate)
SELECT 
    dr.id, 
    p.id, 
    true, 
    true
FROM discord_roles dr, permissions p
WHERE dr.name = 'Server Manager' 
AND p.code NOT IN ('admin.backup', 'admin.settings');

-- Administrators têm permissões de moderação
INSERT INTO role_permissions (role_id, permission_id, is_granted, can_delegate)
SELECT 
    dr.id, 
    p.id, 
    true, 
    false
FROM discord_roles dr, permissions p
WHERE dr.name IN ('Senior Administrator', 'Adminstrator')
AND p.category IN ('forum', 'moderation', 'applications');

-- Moderators têm permissões básicas de moderação
INSERT INTO role_permissions (role_id, permission_id, is_granted, can_delegate)
SELECT 
    dr.id, 
    p.id, 
    true, 
    false
FROM discord_roles dr, permissions p
WHERE dr.name = 'Moderator'
AND p.code IN (
    'forum.create', 'forum.reply', 'forum.edit_own', 'forum.delete_own',
    'forum.like', 'forum.follow', 'forum.report',
    'mod.view', 'mod.delete_any'
);

-- Faction Leaders podem gerenciar suas facções
INSERT INTO role_permissions (role_id, permission_id, is_granted, can_delegate)
SELECT 
    dr.id, 
    p.id, 
    true, 
    false
FROM discord_roles dr, permissions p
WHERE dr.name IN ('Legal Leader', 'Illegal Leader', 'White House', 'FBI', 'SAPD')
AND p.category = 'faction';

-- Membros verificados têm permissões básicas do fórum
INSERT INTO role_permissions (role_id, permission_id, is_granted, can_delegate)
SELECT 
    dr.id, 
    p.id, 
    true, 
    false
FROM discord_roles dr, permissions p
WHERE dr.name = 'Verfied'
AND p.code IN (
    'forum.create', 'forum.reply', 'forum.edit_own', 
    'forum.delete_own', 'forum.like', 'forum.follow',
    'forum.report', 'faction.view', 'apps.submit',
    'apps.view_own'
);

-- Guests só podem ver
INSERT INTO role_permissions (role_id, permission_id, is_granted, can_delegate)
SELECT 
    dr.id, 
    p.id, 
    true, 
    false
FROM discord_roles dr, permissions p
WHERE dr.name = 'Guest'
AND p.code IN ('forum.view', 'faction.view');
