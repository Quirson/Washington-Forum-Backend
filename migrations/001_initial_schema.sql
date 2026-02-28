-- ============================================
-- FORUM BACKEND - SA-MP ROLEPLAY COMMUNITY
-- Sistema Complexo tipo Facebook com RBAC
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
    updated_at TIMESTAMP DEFAULT NOW(),
    
    -- Índices
    INDEX idx_users_username (username),
    INDEX idx_users_discord_id (discord_id),
    INDEX idx_users_samp_name (samp_name),
    INDEX idx_users_join_date (join_date DESC)
);

-- ===== ROLES DO DISCORD (EXATAMENTE AS SUAS) =====
CREATE TABLE discord_roles (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    discord_role_id VARCHAR(50) UNIQUE NOT NULL,
    name VARCHAR(100) NOT NULL,
    display_name VARCHAR(100),
    color VARCHAR(7),
    priority INT DEFAULT 0, -- Quanto maior, mais poder
    is_staff BOOLEAN DEFAULT FALSE,
    is_hidden BOOLEAN DEFAULT FALSE,
    permissions_mask BIGINT DEFAULT 0,
    created_at TIMESTAMP DEFAULT NOW(),
    
    INDEX idx_discord_roles_priority (priority DESC),
    INDEX idx_discord_roles_name (name)
);

-- ===== RELAÇÃO USUÁRIO-ROLES =====
CREATE TABLE user_discord_roles (
    user_id UUID REFERENCES users(id) ON DELETE CASCADE,
    role_id UUID REFERENCES discord_roles(id) ON DELETE CASCADE,
    assigned_at TIMESTAMP DEFAULT NOW(),
    assigned_by UUID REFERENCES users(id),
    
    PRIMARY KEY (user_id, role_id),
    INDEX idx_user_roles_user (user_id),
    INDEX idx_user_roles_role (role_id)
);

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
    updated_at TIMESTAMP DEFAULT NOW(),
    
    INDEX idx_factions_type (type),
    INDEX idx_factions_name (name)
);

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
    
    UNIQUE(faction_id, user_id) WHERE leave_date IS NULL,
    INDEX idx_faction_members_user (user_id),
    INDEX idx_faction_members_faction (faction_id),
    INDEX idx_faction_members_rank (rank_level DESC)
);

-- ===== SISTEMA DE PERMISSÕES RBAC =====
CREATE TABLE permissions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    code VARCHAR(100) UNIQUE NOT NULL,
    name VARCHAR(100),
    description TEXT,
    category VARCHAR(50),
    
    INDEX idx_permissions_code (code),
    INDEX idx_permissions_category (category)
);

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
    
    PRIMARY KEY (user_id, permission_id),
    INDEX idx_user_overrides_user (user_id)
);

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
    created_at TIMESTAMP DEFAULT NOW(),
    
    INDEX idx_categories_parent (parent_id),
    INDEX idx_categories_order (display_order),
    INDEX idx_categories_slug (slug)
);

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
    updated_at TIMESTAMP DEFAULT NOW(),
    
    -- Índices
    INDEX idx_threads_category (category_id),
    INDEX idx_threads_author (author_id),
    INDEX idx_threads_faction (faction_id),
    INDEX idx_threads_pinned (is_pinned DESC, created_at DESC),
    INDEX idx_threads_last_reply (last_reply_at DESC),
    INDEX idx_threads_created (created_at DESC)
);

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
    updated_at TIMESTAMP DEFAULT NOW(),
    
    -- Índices
    INDEX idx_replies_thread (thread_id),
    INDEX idx_replies_author (author_id),
    INDEX idx_replies_parent (parent_id),
    INDEX idx_replies_created (created_at DESC)
);

-- ===== SISTEMA DE APLICAÇÕES/FORMULÁRIOS =====
CREATE TABLE form_templates (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    name VARCHAR(100) NOT NULL,
    code VARCHAR(50) UNIQUE NOT NULL,
    description TEXT,
    is_active BOOLEAN DEFAULT TRUE,
    
    -- Quem pode enviar
    min_role_priority INT DEFAULT 0,
    allowed_faction_ids UUID[] DEFAULT '{}',
    require_discord_linked BOOLEAN DEFAULT FALSE,
    require_samp_linked BOOLEAN DEFAULT FALSE,
    
    -- Quem pode revisar
    reviewer_role_priority INT DEFAULT 0,
    reviewer_faction_ids UUID[] DEFAULT '{}',
    
    -- Configuração
    fields JSONB NOT NULL,
    workflow JSONB DEFAULT '{"stages": ["pending", "under_review", "approved", "rejected"]}',
    
    created_at TIMESTAMP DEFAULT NOW(),
    updated_at TIMESTAMP DEFAULT NOW(),
    
    INDEX idx_form_templates_code (code),
    INDEX idx_form_templates_active (is_active)
);

CREATE TABLE form_submissions (
    id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    template_id UUID REFERENCES form_templates(id),
    user_id UUID REFERENCES users(id) ON DELETE CASCADE,
    
    -- Dados
    data JSONB NOT NULL,
    status VARCHAR(20) DEFAULT 'pending',
    
    -- Revisão
    reviewed_by UUID REFERENCES users(id),
    reviewed_at TIMESTAMP,
    review_notes TEXT,
    decision_reason TEXT,
    
    -- Metadados
    created_at TIMESTAMP DEFAULT NOW(),
    updated_at TIMESTAMP DEFAULT NOW(),
    
    -- Índices
    INDEX idx_form_submissions_user (user_id),
    INDEX idx_form_submissions_template (template_id),
    INDEX idx_form_submissions_status (status),
    INDEX idx_form_submissions_created (created_at DESC)
);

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
    created_at TIMESTAMP DEFAULT NOW(),
    
    INDEX idx_notifications_user (user_id),
    INDEX idx_notifications_read (is_read),
    INDEX idx_notifications_created (created_at DESC),
    INDEX idx_notifications_type (type)
);

-- ===== AUDIT LOG (QUEM FEZ O QUE) =====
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
    created_at TIMESTAMP DEFAULT NOW(),
    
    INDEX idx_audit_logs_user (user_id),
    INDEX idx_audit_logs_action (action),
    INDEX idx_audit_logs_created (created_at DESC),
    INDEX idx_audit_logs_entity (entity_type, entity_id)
);

-- ===== SISTEMA DE SEGUIDORES =====
CREATE TABLE followers (
    follower_id UUID REFERENCES users(id) ON DELETE CASCADE,
    following_id UUID REFERENCES users(id) ON DELETE CASCADE,
    created_at TIMESTAMP DEFAULT NOW(),
    
    PRIMARY KEY (follower_id, following_id),
    INDEX idx_followers_follower (follower_id),
    INDEX idx_followers_following (following_id)
);

-- ===== LIKES/REAÇÕES =====
CREATE TABLE likes (
    user_id UUID REFERENCES users(id) ON DELETE CASCADE,
    thread_id UUID REFERENCES threads(id) ON DELETE CASCADE,
    created_at TIMESTAMP DEFAULT NOW(),
    
    PRIMARY KEY (user_id, thread_id),
    INDEX idx_likes_thread (thread_id),
    INDEX idx_likes_user (user_id)
);

-- ===== VIEWS/VISUALIZAÇÕES =====
CREATE TABLE thread_views (
    thread_id UUID REFERENCES threads(id) ON DELETE CASCADE,
    user_id UUID REFERENCES users(id) ON DELETE CASCADE,
    ip_address INET,
    viewed_at TIMESTAMP DEFAULT NOW(),
    
    INDEX idx_thread_views_thread (thread_id),
    INDEX idx_thread_views_user (user_id),
    INDEX idx_thread_views_time (viewed_at DESC)
);

-- ===== SUBSCRIÇÕES A THREADS =====
CREATE TABLE thread_subscriptions (
    user_id UUID REFERENCES users(id) ON DELETE CASCADE,
    thread_id UUID REFERENCES threads(id) ON DELETE CASCADE,
    created_at TIMESTAMP DEFAULT NOW(),
    
    PRIMARY KEY (user_id, thread_id),
    INDEX idx_thread_subs_user (user_id),
    INDEX idx_thread_subs_thread (thread_id)
);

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
    uploaded_at TIMESTAMP DEFAULT NOW(),
    
    INDEX idx_media_user (user_id),
    INDEX idx_media_uploaded (uploaded_at DESC)
);

-- ===== RELACIONAMENTO MEDIA-ENTIDADE =====
CREATE TABLE media_relations (
    media_id UUID REFERENCES media(id) ON DELETE CASCADE,
    entity_type VARCHAR(50) NOT NULL,
    entity_id UUID NOT NULL,
    created_at TIMESTAMP DEFAULT NOW(),
    
    PRIMARY KEY (media_id, entity_type, entity_id),
    INDEX idx_media_relations_entity (entity_type, entity_id)
);

-- ============================================
-- INSERIR DADOS INICIAIS
-- ============================================

-- Inserir PERMISSÕES BÁSICAS
INSERT INTO permissions (code, name, description, category) VALUES
-- Forum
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

-- Inserir CATEGORIAS INICIAIS
INSERT INTO categories (name, description, slug, icon, color, display_order, min_role_priority) VALUES
('News & Announcements', 'Server news and important announcements', 'news', '📢', '#FF6B6B', 1, 0),
('General Discussion', 'General server discussion', 'general', '💬', '#4ECDC4', 2, 0),
('Server Updates', 'Game server updates and changelogs', 'updates', '🔄', '#45B7D1', 3, 0),
('Community Content', 'Community-created content', 'content', '🎨', '#96CEB4', 4, 0),
('Help & Support', 'Help and support section', 'help', '❓', '#FFEAA7', 5, 0),
('Staff Section', 'Staff-only discussions', 'staff', '🛡️', '#DDA0DD', 6, 50), -- Apenas staff
('Government', 'Government organizations discussions', 'government', '🏛️', '#98D8C8', 7, 10),
('Factions', 'Faction-specific discussions', 'factions', '⚔️', '#F7DC6F', 8, 0);

-- Inserir FACTIONS INICIAIS (baseado nas suas roles)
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

-- Criar TRIGGER para updated_at
CREATE OR REPLACE FUNCTION update_updated_at_column()
RETURNS TRIGGER AS $$
BEGIN
    NEW.updated_at = NOW();
    RETURN NEW;
END;
$$ language 'plpgsql';

-- Aplicar triggers às tabelas
CREATE TRIGGER update_users_updated_at BEFORE UPDATE ON users FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();
CREATE TRIGGER update_factions_updated_at BEFORE UPDATE ON factions FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();
CREATE TRIGGER update_threads_updated_at BEFORE UPDATE ON threads FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();
CREATE TRIGGER update_replies_updated_at BEFORE UPDATE ON replies FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();
CREATE TRIGGER update_form_submissions_updated_at BEFORE UPDATE ON form_submissions FOR EACH ROW EXECUTE FUNCTION update_updated_at_column();
