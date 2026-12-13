-- Global alert lists order by alert time across clients.
CREATE INDEX egress_events_at ON egress_events(at);
