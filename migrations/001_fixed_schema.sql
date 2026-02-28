-- ============================================
-- FORUM BACKEND - SA-MP ROLEPLAY COMMUNITY
-- SISTEMA COMPLEXO COM SINTAXE POSTGRESQL CORRETA
-- ============================================

-- ===== USUÁRIOS =====
CREATE TABLE users (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    username VARCHAR(50) UNIQUE NOT NULL,
    email VARCHAR(255) UNIQUE NOT NULL,
    password_hash VARCHAR(255),
    avatar_url VARCHAR(500),
    
    -- Integrações
    discord_id VARCHAR(50) UNIQUE,
    discord_username VARCHAR(100),
    discord_avatar VARCHAR(500),
    samp_name VARCHAR(50),
    samp_faction VARCHAR(50),
    samp_rank VARCHAR(50),
    
    -- Estatísticas
    total_posts INT DEFAULT 0,
    total_likes INT DEFAULT 0,
    total_followers INT DEFAULT 0,
    total_following INT DEFAULT 0,
    
    -- Status
    join_date TIMESTAMP DEFAULT NOW(),
    last_seen TIMESTAMP DEFAULT NOW(),
    last_ip INET,
    is_banned BOOLEAN DEFAULT FALSE,
    ban_reason TEXT,
    banned_until TIMESTAMP,
    
    -- Metadados
    created_at TIMESTAMP DEFAULT NOW(),
    updated_at TIMESTAMP DEFAULT NOW()
);

CREATE INDEX idx_users_username ON users(username);
CREATE INDEX idx_users_discord_id ON users(discord_id);
CREATE INDEX idx_users_samp_name ON users(samp_name);
CREATE INDEX idx_users_join_date ON users(join_date);

-- ===== ROLES DO DISCORD =====
CREATE TABLE discord_roles (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    discord_role_id VARCHAR(50) UNIQUE NOT NULL,
    name VARCHAR(100) NOT NULL,
    display_name VARCHAR(100),
    color VARCHAR(7),
    priority INT DEFAULT 0,
    is_staff BOOLEAN DEFAULT FALSE,
    is_hidden BOOLEAN DEFAULT FALSE,
    permissions_mask BIGINT DEFAULT 0,
    created_at TIMESTAMP DEFAULT NOW()
);

CREATE INDEX idx_discord_roles_priority ON discord_roles(priority);
CREATE INDEX idx_discord_roles_name ON discord_roles(name);

-- ===== RELAÇÃO USUÁRIO-ROLES =====
CREATE TABLE user_discord_roles (
    user_id UUID REFERENCES users(id) ON DELETE CASCADE,
    role_id UUID REFERENCES discord_roles(id) ON DELETE CASCADE,
    assigned_at TIMESTAMP DEFAULT NOW(),
    assigned_by UUID REFERENCES users(id),
    PRIMARY KEY (user_id, role_id)
);

CREATE INDEX idx_user_roles_user ON user_discord_roles(user_id);
CREATE INDEX idx_user_roles_role ON user_discord_roles(role_id);

-- ===== FACTIONS/ORGANIZAÇÕES =====
CREATE TABLE factions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name VARCHAR(100) NOT NULL,
    tag VARCHAR(10),
    type VARCHAR(20) CHECK (type IN ('government', 'legal', 'illegal', 'department', 'gang', 'mafia')),
    description TEXT,
    color VARCHAR(7),
    discord_role_id VARCHAR(50),
    discord_channel_id VARCHAR(50),
    is_hidden BOOLEAN DEFAULT FALSE,
    max_members INT,
    created_at TIMESTAMP DEFAULT NOW(),
    updated_at TIMESTAMP DEFAULT NOW()
);

CREATE INDEX idx_factions_type ON factions(type);
CREATE INDEX idx_factions_name ON factions(name);

-- ===== MEMBROS DAS FACTIONS =====
CREATE TABLE faction_members (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    faction_id UUID REFERENCES factions(id) ON DELETE CASCADE,
    user_id UUID REFERENCES users(id) ON DELETE CASCADE,
    rank_title VARCHAR(50) DEFAULT 'Member',
    rank_level INT DEFAULT 0,
    is_leader BOOLEAN DEFAULT FALSE,
    is_subleader BOOLEAN DEFAULT FALSE,
    permissions JSONB DEFAULT '{}',
    join_date TIMESTAMP DEFAULT NOW(),
    leave_date TIMESTAMP,
    CONSTRAINT unique_active_member UNIQUE(faction_id, user_id) 
        WHERE leave_date IS NULL
);

CREATE INDEX idx_faction_members_user ON faction_members(user_id);
CREATE INDEX idx_faction_members_faction ON faction_members(faction_id);
CREATE INDEX idx_faction_members_rank ON faction_members(rank_level);

-- ===== SISTEMA DE PERMISSÕES RBAC =====
CREATE TABLE permissions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    code VARCHAR(100) UNIQUE NOT NULL,
    name VARCHAR(100),
    description TEXT,
    category VARCHAR(50)
);

CREATE INDEX idx_permissions_code ON permissions(code);
CREATE INDEX idx_permissions_category ON permissions(category);

-- ===== HERANÇA DE PERMISSÕES POR ROLE =====
CREATE TABLE role_permissions (
    role_id UUID REFERENCES discord_roles(id) ON DELETE CASCADE,
    permission_id UUID REFERENCES permissions(id) ON DELETE CASCADE,
    is_granted BOOLEAN DEFAULT TRUE,
    can_delegate BOOLEAN DEFAULT FALSE,
    PRIMARY KEY (role_id, permission_id)
);

-- ===== OVERRIDES DE PERMISSÃO POR USUÁRIO =====
CREATE TABLE user_permission_overrides (
    user_id UUID REFERENCES users(id) ON DELETE CASCADE,
    permission_id UUID REFERENCES permissions(id) ON DELETE CASCADE,
    is_granted BOOLEAN NOT NULL,
    expires_at TIMESTAMP,
    reason TEXT,
    set_by UUID REFERENCES users(id),
    set_at TIMESTAMP DEFAULT NOW(),
    PRIMARY KEY (user_id, permission_id)
);

CREATE INDEX idx_user_overrides_user ON user_permission_overrides(user_id);

-- ===== FÓRUM - CATEGORIAS =====
CREATE TABLE categories (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name VARCHAR(100) NOT NULL,
    description TEXT,
    parent_id UUID REFERENCES categories(id),
    display_order INT DEFAULT 0,
    slug VARCHAR(100) UNIQUE,
    icon VARCHAR(50),
    color VARCHAR(7),
    is_locked BOOLEAN DEFAULT FALSE,
    is_hidden BOOLEAN DEFAULT FALSE,
    min_role_priority INT DEFAULT 0,
    allowed_faction_types VARCHAR(100)[] DEFAULT '{}',
    thread_count INT DEFAULT 0,
    last_thread_at TIMESTAMP,
    created_at TIMESTAMP DEFAULT NOW()
);

CREATE INDEX idx_categories_parent ON categories(parent_id);
CREATE INDEX idx_categories_order ON categories(display_order);
CREATE INDEX idx_categories_slug ON categories(slug);

-- ===== THREADS/TÓPICOS =====
CREATE TABLE threads (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    title VARCHAR(255) NOT NULL,
    slug VARCHAR(300) UNIQUE,
    content TEXT NOT NULL,
    author_id UUID REFERENCES users(id) ON DELETE SET NULL,
    category_id UUID REFERENCES categories(id) ON DELETE CASCADE,
    faction_id UUID REFERENCES factions(id) ON DELETE SET NULL,
    
    -- Status
    is_pinned BOOLEAN DEFAULT FALSE,
    is_locked BOOLEAN DEFAULT FALSE,
    is_hidden BOOLEAN DEFAULT FALSE,
    is_announcement BOOLEAN DEFAULT FALSE,
    
    -- Estatísticas
    view_count INT DEFAULT 0,
    like_count INT DEFAULT 0,
    reply_count INT DEFAULT 0,
    
    -- Metadados
    last_reply_at TIMESTAMP,
    last_reply_by UUID REFERENCES users(id),
    tags VARCHAR(50)[] DEFAULT '{}',
    
    created_at TIMESTAMP DEFAULT NOW(),
    updated_at TIMESTAMP DEFAULT NOW()
);

CREATE INDEX idx_threads_category ON threads(category_id);
CREATE INDEX idx_threads_author ON threads(author_id);
CREATE INDEX idx_threads_faction ON threads(faction_id);
CREATE INDEX idx_threads_pinned ON threads(is_pinned, created_at);
CREATE INDEX idx_threads_last_reply ON threads(last_reply_at);
CREATE INDEX idx_threads_created ON threads(created_at);

-- ===== RESPOSTAS/COMENTÁRIOS =====
CREATE TABLE replies (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    thread_id UUID REFERENCES threads(id) ON DELETE CASCADE,
    author_id UUID REFERENCES users(id) ON DELETE SET NULL,
    content TEXT NOT NULL,
    parent_id UUID REFERENCES replies(id),
    
    -- Status
    is_hidden BOOLEAN DEFAULT FALSE,
    is_deleted BOOLEAN DEFAULT FALSE,
    
    -- Engajamento
    like_count INT DEFAULT 0,
    
    created_at TIMESTAMP DEFAULT NOW(),
    updated_at TIMESTAMP DEFAULT NOW()
);

CREATE INDEX idx_replies_thread ON replies(thread_id);
CREATE INDEX idx_replies_author ON replies(author_id);
CREATE INDEX idx_replies_parent ON replies(parent_id);
CREATE INDEX idx_replies_created ON replies(created_at);

-- ===== SISTEMA DE APLICAÇÕES =====
CREATE TABLE form_templates (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name VARCHAR(100) NOT NULL,
    code VARCHAR(50) UNIQUE NOT NULL,
    description TEXT,
    is_active BOOLEAN DEFAULT TRUE,
    
    min_role_priority INT DEFAULT 0,
    allowed_faction_ids UUID[] DEFAULT '{}',
    require_discord_linked BOOLEAN DEFAULT FALSE,
    require_samp_linked BOOLEAN DEFAULT FALSE,
    
    reviewer_role_priority INT DEFAULT 0,
    reviewer_faction_ids UUID[] DEFAULT '{}',
    
    fields JSONB NOT NULL,
    workflow JSONB DEFAULT '{"stages": ["pending", "under_review", "approved", "rejected"]}',
    
    created_at TIMESTAMP DEFAULT NOW(),
    updated_at TIMESTAMP DEFAULT NOW()
);

CREATE INDEX idx_form_templates_code ON form_templates(code);
CREATE INDEX idx_form_templates_active ON form_templates(is_active);

CREATE TABLE form_submissions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    template_id UUID REFERENCES form_templates(id),
    user_id UUID REFERENCES users(id) ON DELETE CASCADE,
    
    data JSONB NOT NULL,
    status VARCHAR(20) DEFAULT 'pending',
    
    reviewed_by UUID REFERENCES users(id),
    reviewed_at TIMESTAMP,
    review_notes TEXT,
    decision_reason TEXT,
    
    created_at TIMESTAMP DEFAULT NOW(),
    updated_at TIMESTAMP DEFAULT NOW()
);

CREATE INDEX idx_form_submissions_user ON form_submissions(user_id);
CREATE INDEX idx_form_submissions_template ON form_submissions(template_id);
CREATE INDEX idx_form_submissions_status ON form_submissions(status);
CREATE INDEX idx_form_submissions_created ON form_submissions(created_at);

-- ===== SISTEMA DE NOTIFICAÇÕES =====
CREATE TABLE notifications (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID REFERENCES users(id) ON DELETE CASCADE,
    type VARCHAR(50) NOT NULL,
    title VARCHAR(255),
    message TEXT,
    data JSONB,
    is_read BOOLEAN DEFAULT FALSE,
    related_id UUID,
    related_type VARCHAR(50),
    expires_at TIMESTAMP,
    created_at TIMESTAMP DEFAULT NOW()
);

CREATE INDEX idx_notifications_user ON notifications(user_id);
CREATE INDEX idx_notifications_read ON notifications(is_read);
CREATE INDEX idx_notifications_created ON notifications(created_at);
CREATE INDEX idx_notifications_type ON notifications(type);

-- ===== AUDIT LOG =====
CREATE TABLE audit_logs (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID REFERENCES users(id) ON DELETE SET NULL,
    action VARCHAR(100) NOT NULL,
    entity_type VARCHAR(50),
    entity_id UUID,
    old_values JSONB,
    new_values JSONB,
    ip_address INET,
    user_agent TEXT,
    created_at TIMESTAMP DEFAULT NOW()
);

CREATE INDEX idx_audit_logs_user ON audit_logs(user_id);
CREATE INDEX idx_audit_logs_action ON audit_logs(action);
CREATE INDEX idx_audit_logs_created ON audit_logs(created_at);
CREATE INDEX idx_audit_logs_entity ON audit_logs(entity_type, entity_id);

-- ===== SISTEMA DE SEGUIDORES =====
CREATE TABLE followers (
    follower_id UUID REFERENCES users(id) ON DELETE CASCADE,
    following_id UUID REFERENCES users(id) ON DELETE CASCADE,
    created_at TIMESTAMP DEFAULT NOW(),
    PRIMARY KEY (follower_id, following_id)
);

CREATE INDEX idx_followers_follower ON followers(follower_id);
CREATE INDEX idx_followers_following ON followers(following_id);

-- ===== LIKES/REAÇÕES =====
CREATE TABLE likes (
    user_id UUID REFERENCES users(id) ON DELETE CASCADE,
    thread_id UUID REFERENCES threads(id) ON DELETE CASCADE,
    created_at TIMESTAMP DEFAULT NOW(),
    PRIMARY KEY (user_id, thread_id)
);

CREATE INDEX idx_likes_thread ON likes(thread_id);
CREATE INDEX idx_likes_user ON likes(user_id);

-- ===== VIEWS/VISUALIZAÇÕES =====
CREATE TABLE thread_views (
    thread_id UUID REFERENCES threads(id) ON DELETE CASCADE,
    user_id UUID REFERENCES users(id) ON DELETE CASCADE,
    ip_address INET,
    viewed_at TIMESTAMP DEFAULT NOW()
);

CREATE INDEX idx_thread_views_thread ON thread_views(thread_id);
CREATE INDEX idx_thread_views_user ON thread_views(user_id);
CREATE INDEX idx_thread_views_time ON thread_views(viewed_at);

-- ===== SUBSCRIÇÕES A THREADS =====
CREATE TABLE thread_subscriptions (
    user_id UUID REFERENCES users(id) ON DELETE CASCADE,
    thread_id UUID REFERENCES threads(id) ON DELETE CASCADE,
    created_at TIMESTAMP DEFAULT NOW(),
    PRIMARY KEY (user_id, thread_id)
);

CREATE INDEX idx_thread_subs_user ON thread_subscriptions(user_id);
CREATE INDEX idx_thread_subs_thread ON thread_subscriptions(thread_id);

-- ===== MEDIA/UPLOADS =====
CREATE TABLE media (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id UUID REFERENCES users(id) ON DELETE CASCADE,
    filename VARCHAR(255),
    filepath VARCHAR(500) NOT NULL,
    thumbnail_path VARCHAR(500),
    mime_type VARCHAR(100) NOT NULL,
    file_size BIGINT NOT NULL,
    width INT,
    height INT,
    is_public BOOLEAN DEFAULT TRUE,
    uploaded_at TIMESTAMP DEFAULT NOW()
);

CREATE INDEX idx_media_user ON media(user_id);
CREATE INDEX idx_media_uploaded ON media(uploaded_at);

-- ===== RELACIONAMENTO MEDIA-ENTIDADE =====
CREATE TABLE media_relations (
    media_id UUID REFERENCES media(id) ON DELETE CASCADE,
    entity_type VARCHAR(50) NOT NULL,
    entity_id UUID NOT NULL,
    created_at TIMESTAMP DEFAULT NOW(),
    PRIMARY KEY (media_id, entity_type, entity_id)
);

CREATE INDEX idx_media_relations_entity ON media_relations(entity_type, entity_id);

-- ============================================
-- INSERIR DADOS INICIAIS
-- ============================================

-- Permissões
INSERT INTO permissions (code, name, description, category) VALUES
('forum.create', 'Create Threads', 'Create new threads', 'forum'),
('forum.reply', 'Reply to Threads', 'Reply to existing threads', 'forum'),
('forum.edit_own', 'Edit Own Content', 'Edit own threads and replies', 'forum'),
('forum.delete_own', 'Delete Own Content', 'Delete own threads and replies', 'forum'),
('forum.like', 'Like Content', 'Like threads and replies', 'forum'),
('forum.follow', 'Follow Users', 'Follow other users', 'forum'),
('forum.report', 'Report Content', 'Report inappropriate content', 'forum'),

-- Moderation
('mod.view', 'View Moderation', 'View moderation queue', 'moderation'),
('mod.edit_any', 'Edit Any Content', 'Edit any thread or reply', 'moderation'),
('mod.delete_any', 'Delete Any Content', 'Delete any thread or reply', 'moderation'),
('mod.pin', 'Pin Threads', 'Pin important threads', 'moderation'),
('mod.lock', 'Lock Threads', 'Lock threads from new replies', 'moderation'),
('mod.ban_users', 'Ban Users', 'Ban users from the forum', 'moderation'),
('mod.view_reports', 'View Reports', 'View user reports', 'moderation'),
('mod.audit_logs', 'View Audit Logs', 'View system audit logs', 'moderation'),

-- Factions
('faction.view', 'View Factions', 'View faction information', 'faction'),
('faction.join', 'Join Factions', 'Join factions (if open)', 'faction'),
('faction.leave', 'Leave Factions', 'Leave current faction', 'faction'),
('faction.manage_members', 'Manage Members', 'Manage faction members', 'faction'),
('faction.edit_info', 'Edit Faction Info', 'Edit faction information', 'faction'),
('faction.create_thread', 'Create Faction Threads', 'Create threads in faction sections', 'faction'),

-- Applications
('apps.submit', 'Submit Applications', 'Submit applications/forms', 'applications'),
('apps.view_own', 'View Own Applications', 'View own applications', 'applications'),
('apps.review', 'Review Applications', 'Review applications (if reviewer)', 'applications'),
('apps.view_all', 'View All Applications', 'View all applications (staff)', 'applications'),

-- Administration
('admin.roles', 'Manage Roles', 'Manage user roles and permissions', 'administration'),
('admin.factions', 'Manage Factions', 'Manage factions structure', 'administration'),
('admin.categories', 'Manage Categories', 'Manage forum categories', 'administration'),
('admin.settings', 'Manage Settings', 'Manage forum settings', 'administration'),
('admin.backup', 'Backup System', 'Create system backups', 'administration'),
('admin.view_stats', 'View Statistics', 'View system statistics', 'administration');

-- Categories
INSERT INTO categories (name, description, slug, icon, color, display_order, min_role_priority) VALUES
('News & Announcements', 'Server news and important announcements', 'news', '📢', '#FF6B6B', 1, 0),
('General Discussion', 'General server discussion', 'general', '💬', '#4ECDC4', 2, 0),
('Server Updates', 'Game server updates and changelogs', 'updates', '🔄', '#45B7D1', 3, 0),
('Community Content', 'Community-created content', 'content', '🎨', '#96CEB4', 4, 0),
('Help & Support', 'Help and support section', 'help', '❓', '#FFEAA7', 5, 0),
('Staff Section', 'Staff-only discussions', 'staff', '🛡️', '#DDA0DD', 6, 50),
('Government', 'Government organizations discussions', 'government', '🏛️', '#98D8C8', 7, 10),
('Factions', 'Faction-specific discussions', 'factions', '⚔️', '#F7DC6F', 8, 0);

-- Factions
INSERT INTO factions (name, tag, type, description, color) VALUES
('White House', 'WH', 'government', 'Highest government authority', '#FFFFFF'),
('FBI', 'FBI', 'government', 'Federal Bureau of Investigation', '#0000FF'),
('SAPD', 'SAPD', 'legal', 'San Andreas Police Department', '#0000FF'),
('Army', 'ARMY', 'legal', 'San Andreas Army', '#008000'),
('SAMD', 'SAMD', 'government', 'San Andreas Medical Department', '#FF0000'),
('Grove Street', 'GROVE', 'illegal', 'Grove Street Families', '#00FF00'),
('Ballas', 'BALLA', 'illegal', 'Ballas Gang', '#800080'),
('Aztecas', 'AZTEC', 'illegal', 'Aztecas Gang', '#FFFF00'),
('Russian Mafia', 'RUS', 'mafia', 'Russian Mafia Organization', '#FF0000'),
('Italian Mafia', 'ITA', 'mafia', 'Italian Mafia Organization', '#008000');

-- Trigger para updated_at
CREATE OR REPLACE FUNCTION update_updated_at_column()
RETURNS TRIGGER AS $$
BEGIN
    NEW.updated_at = NOW();
    RETURN NEW;
END;
$$ language 'plpgsql';

-- Aplicar triggers
CREATE TRIGGER update_users_updated_at BEFORE UPDATE ON users FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();
CREATE TRIGGER update_factions_updated_at BEFORE UPDATE ON factions FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();
CREATE TRIGGER update_threads_updated_at BEFORE UPDATE ON threads FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();
CREATE TRIGGER update_replies_updated_at BEFORE UPDATE ON replies FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();
CREATE TRIGGER update_form_submissions_updated_at BEFORE UPDATE ON form_submissions FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();
