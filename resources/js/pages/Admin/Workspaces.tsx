import { Building2 } from '../../components/icons';
import { AdminShell, EmptyState, RowLink, adminUrl, type Workspace } from '../../components/Admin';
import { CompanyMark, type Logo } from '../../components/Catalog';

type Company = Workspace & { role: 'admin' | 'rep'; logo: Logo | null };

export default function Workspaces({ companies }: { companies: Company[] }) {
    return (
        <AdminShell title="Empresas">
            {companies.length === 0 ? (
                <EmptyState icon={Building2} title="Todavía no formás parte de ninguna empresa">
                    Cuando un administrador te invite a su empresa, vas a verla acá.
                </EmptyState>
            ) : (
                <ul className="admin-register max-w-2xl" aria-label="Empresas">
                    {companies.map((company) => {
                        const role = company.role === 'admin' ? 'Administrador' : 'Vendedor';
                        return (
                            <RowLink
                                key={company.id}
                                href={adminUrl(company, '')}
                                label={`Abrir ${company.name}, ${role}`}
                                mark={<CompanyMark name={company.name} logo={company.logo} square />}
                            >
                                <strong className="text-base leading-5 font-semibold text-white">{company.name}</strong>
                                <small>{role}</small>
                            </RowLink>
                        );
                    })}
                </ul>
            )}
        </AdminShell>
    );
}
