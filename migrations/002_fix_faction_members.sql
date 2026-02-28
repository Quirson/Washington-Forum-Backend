-- Corrigir faction_members
DROP TABLE IF EXISTS faction_members CASCADE;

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
    leave_date TIMESTAMP
);

-- Criar constraint única manualmente (PostgreSQL não suporta WHERE em UNIQUE na criação)
CREATE UNIQUE INDEX unique_active_member 
ON faction_members(faction_id, user_id) 
WHERE leave_date IS NULL;

CREATE INDEX idx_faction_members_user ON faction_members(user_id);
CREATE INDEX idx_faction_members_faction ON faction_members(faction_id);
CREATE INDEX idx_faction_members_rank ON faction_members(rank_level);

-- Inserir as roles do Discord com IDs REAIS
UPDATE discord_roles SET discord_role_id = 
CASE name
    WHEN 'Assistant Head Of Staff' THEN '1283254739009667193'
    WHEN 'Supervisor' THEN '1430226732870537256'
    WHEN 'Staff of the Month' THEN '1448319610456641657'
    WHEN 'Content Manager' THEN '1460208307301253172'
    WHEN 'WCRP | Developer' THEN '1433222464481136692'
    WHEN 'WCRP | Scripter' THEN '1437406959073628220'
    WHEN 'WCRP | Mapper' THEN '1437406959711289375'
    WHEN 'Senior Administrator' THEN '1222029744258945104'
    WHEN 'Factions Organizer' THEN '1437406961846190134'
    WHEN 'Ticket Manager' THEN '1437406964207325295'
    WHEN 'Event Manager' THEN '1437406961170776075'
    WHEN 'Adminstrator' THEN '1283254747440353291'
    WHEN 'Moderator' THEN '1221104800163172395'
    WHEN 'Senior Helper' THEN '1460021620633636965'
    WHEN 'Junior Helper' THEN '1220900244766851163'
    WHEN 'STAFF | WCRP' THEN '1271667284989182056'
    WHEN 'Discord Helper' THEN '1437406965746896896'
    WHEN 'Content Creator' THEN '1437406963427311626'
    WHEN 'Donator' THEN '1461343336068681729'
    WHEN 'ProBot ✨' THEN '1437444236768182275'
    WHEN 'Honorable Former Staff Member' THEN '1441437021762621460'
    WHEN 'VIP' THEN '1437406956632408146'
    WHEN 'Important Personnel' THEN '1448995710258118748'
    WHEN 'Server Booster' THEN '1230218985698623548'
    WHEN 'Former Staff Member' THEN '1441437070634520617'
    WHEN 'Legal Leader' THEN '1437407001562054690'
    WHEN 'Illegal Leader' THEN '1437407000534319316'
    WHEN 'Yapper Monkey' THEN '1437406957572067340'
    WHEN 'Veteran Player' THEN '1437406968007626899'
    WHEN 'White House' THEN '1437406971711197195'
    WHEN 'FBI' THEN '1437406974168928276'
    WHEN 'SAPD' THEN '1437406973023879190'
    WHEN 'Army' THEN '1437406975179751485'
    WHEN 'SAMD' THEN '1437406976291373177'
    WHEN 'Radio Center' THEN '1437406998550282343'
    WHEN 'Grove' THEN '1437406977235095624'
    WHEN 'Ballas' THEN '1437406979617329243'
    WHEN 'Vagos' THEN '1437406978556039282'
    WHEN 'Aztecas' THEN '1437406980623958017'
    WHEN 'Rifa' THEN '1437406982364725269'
    WHEN 'The Yakuza' THEN '1437406991201992715'
    WHEN 'Russian Mafia' THEN '1437406996101070910'
    WHEN 'Terrorist' THEN '1437406992372334673'
    WHEN 'Roleplayer' THEN '1449836896661536778'
    WHEN 'Verfied' THEN '1437406969060130856'
    WHEN 'Guest' THEN '1437406970037665802'
END;

-- Verificar
SELECT name, discord_role_id FROM discord_roles WHERE discord_role_id IS NOT NULL LIMIT 10;
