package cli

import "goodkind.io/tack/core/audit"

// AuditDependencies groups the services that a command uses to identify
// its operator and record the work it performs.
type AuditDependencies struct {
	Identity audit.OperatorIdentitySource
	Outbox   audit.OutboxWriter
	Reads    audit.ReadLifecycle
}

// Audit returns the audit services that the root command configured.
//
// A child command can share its parent's operator identity and outbox
// while recording a separate operation.
//
//	AuditDependencies{Identity: GitConfigOperatorSource{}}
func (f *Factory) Audit() AuditDependencies {
	return AuditDependencies{
		Identity: f.operatorSource,
		Outbox:   f.auditOutbox,
		Reads:    f.auditReads,
	}
}

// SetOperatorIdentitySource stores the source selected for the root
// command.
//
// Commands use this source to identify the actor for the audit record.
//
//	GitConfigOperatorSource{}
func (f *Factory) SetOperatorIdentitySource(source audit.OperatorIdentitySource) {
	f.operatorSource = source
}

// SetAuditOutbox stores the outbox used by audited commands.
//
// If the outbox supports Close, the factory saves it for shutdown.
//
//	nil
func (f *Factory) SetAuditOutbox(outbox audit.OutboxWriter) {
	f.auditOutbox = outbox
	closer, ok := outbox.(auditOutboxCloser)
	if ok {
		f.auditOutboxCloser = closer
	} else {
		f.auditOutboxCloser = nil
	}
}

// SetAuditInfrastructureProbe stores the infrastructure probe used only
// when a command creates its own audit infrastructure.
//
// Passing nil clears the probe after setup.
//
//	nil
func (f *Factory) SetAuditInfrastructureProbe(probe audit.InfrastructureProbe) {
	f.auditInfrastructureProbe = probe
}

// AuditInfrastructureProbe returns the infrastructure probe for a command
// that creates its own audit infrastructure.
//
// Ordinary commands can leave the probe unset.
//
//	nil
func (f *Factory) AuditInfrastructureProbe() audit.InfrastructureProbe {
	return f.auditInfrastructureProbe
}

// SetAuditReads stores the read lifecycle store that records operator
// reads.
//
// Commands use this store to record read attempts and their outcomes.
//
//	nil
func (f *Factory) SetAuditReads(reads audit.ReadLifecycle) {
	f.auditReads = reads
}

// CloseAuditOutbox releases the database pool used by audited commands.
//
// CloseAuditOutbox calls Close only when the outbox supports it.
//
//	Effect: The outbox releases its database connections.
func (f *Factory) CloseAuditOutbox() {
	if f.auditOutboxCloser != nil {
		f.auditOutboxCloser.Close()
	}
}
