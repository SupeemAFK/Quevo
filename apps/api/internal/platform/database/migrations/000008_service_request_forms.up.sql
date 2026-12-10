ALTER TABLE services ADD COLUMN service_request_fields JSONB NOT NULL DEFAULT '[]'::jsonb
    CHECK (jsonb_typeof(service_request_fields) = 'array' AND jsonb_array_length(service_request_fields) <= 5);
ALTER TABLE tickets ADD COLUMN service_request_answers JSONB NOT NULL DEFAULT '[]'::jsonb
    CHECK (jsonb_typeof(service_request_answers) = 'array' AND jsonb_array_length(service_request_answers) <= 5);
