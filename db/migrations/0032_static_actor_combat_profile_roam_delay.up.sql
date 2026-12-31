-- go-metin2 migration: 0032 static_actor_combat_profile_roam_delay up
ALTER TABLE static_actor_combat_profiles
    ADD COLUMN roam_delay_ms BIGINT NOT NULL DEFAULT 0
    CHECK (roam_delay_ms = 0 OR (roam_delay_ms >= 250 AND roam_delay_ms <= 60000));
