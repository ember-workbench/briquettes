DROP TABLE template_prompt_sources;
ALTER TABLE agent_templates
    DROP COLUMN system_prompt_entry_id,
    DROP COLUMN prompt_key,
    DROP COLUMN prompt_library_name,
    DROP COLUMN system_prompt;
DROP TABLE prompt_entries;
DROP TABLE prompt_libraries;
