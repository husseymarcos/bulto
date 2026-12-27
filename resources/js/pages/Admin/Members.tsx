import { Form, Link } from '@inertiajs/react';
import {
    AdminShell,
    CancelCreate,
    DeleteRecord,
    EmptyState,
    Field,
    Pagination,
    RowLink,
    adminUrl,
    useCreateForm,
    type Page,
    type Workspace,
} from '../../components/Admin';
import { Users } from '../../components/icons';
import { Button, Select, TextInput } from '../../components/ui';

type Member = {
    id: number;
    user: { name: string; email: string };
    role: 'admin' | 'rep';
    whatsapp_number: string | null;
    active: boolean;
};

const roleLabels = { admin: 'Administrador', rep: 'Vendedor' };

export default function Members({
    workspace,
    member,
    members,
}: {
    workspace: Workspace;
    member?: Member;
    members?: Page<Member>;
}) {
    const url = adminUrl(workspace, 'members');
    const form = useCreateForm(members?.data.length === 0);
    return (
        <AdminShell
            workspace={workspace}
            section="members"
            title={member ? member.user.name : 'Miembros'}
            action={member && <Link href={url}>Volver a miembros</Link>}
            create={member || form.open ? null : { label: 'Agregar', onClick: form.show }}
        >
            <div className={member ? 'admin-editor' : 'admin-split'}>
                {members && (
                    <div>
                        {members.data.length ? (
                            <ul className="admin-register">
                                {members.data.map((row) => (
                                    <RowLink
                                        key={row.id}
                                        href={`${url}/${row.id}/edit`}
                                        label={`Editar a ${row.user.name}`}
                                    >
                                        <strong>{row.user.name}</strong>
                                        <small>{row.user.email}</small>
                                        <small>
                                            {roleLabels[row.role]} / {row.active ? 'Activo' : 'Inactivo'}
                                        </small>
                                    </RowLink>
                                ))}
                            </ul>
                        ) : (
                            <EmptyState icon={Users} title="Todavía no hay miembros">
                                Sumá a tus vendedores: cada uno tiene sus propios links y ve solo sus pedidos.
                            </EmptyState>
                        )}
                        <Pagination page={members} />
                    </div>
                )}
                <div {...(member ? {} : form.props)}>
                    <Form
                        key={member?.id ?? 'new'}
                        action={member ? `${url}/${member.id}` : url}
                        method={member ? 'put' : 'post'}
                        className="admin-panel"
                        resetOnSuccess={member === undefined}
                        onSuccess={form.close}
                        transform={(values) => ({
                            ...values,
                            active: values.active === 'on',
                            whatsapp_number: values.whatsapp_number || null,
                        })}
                    >
                        {({ errors, processing }) => (
                            <>
                                <h2>{member ? 'Acceso a la empresa' : 'Agregar miembro'}</h2>
                                {member ? (
                                    <p className="admin-context">{member.user.email}</p>
                                ) : (
                                    <Field label="Correo de la cuenta" error={errors.email}>
                                        {(input) => (
                                            <TextInput {...input} name="email" type="email" required maxLength={255} />
                                        )}
                                    </Field>
                                )}
                                <Field label="Rol" error={errors.role}>
                                    {(input) => (
                                        <Select {...input} name="role" defaultValue={member?.role ?? 'rep'}>
                                            <option value="rep">Vendedor</option>
                                            <option value="admin">Administrador</option>
                                        </Select>
                                    )}
                                </Field>
                                <Field label="WhatsApp con código de país" error={errors.whatsapp_number}>
                                    {(input) => (
                                        <TextInput
                                            {...input}
                                            type="tel"
                                            name="whatsapp_number"
                                            maxLength={32}
                                            placeholder="+5491123456789"
                                            defaultValue={member?.whatsapp_number ?? ''}
                                        />
                                    )}
                                </Field>
                                <label className="admin-toggle">
                                    <input type="checkbox" name="active" defaultChecked={member?.active ?? true} />{' '}
                                    Acceso activo
                                </label>
                                <div className="admin-actions">
                                    <Button variant="primary" type="submit" disabled={processing}>
                                        Guardar miembro
                                    </Button>
                                    {!member && <CancelCreate onClick={form.close} />}
                                </div>
                            </>
                        )}
                    </Form>
                </div>
            </div>
            {member && (
                <DeleteRecord
                    url={`${url}/${member.id}`}
                    label="Eliminar miembro"
                    message="¿Quitar el acceso de este miembro a la empresa?"
                />
            )}
        </AdminShell>
    );
}
