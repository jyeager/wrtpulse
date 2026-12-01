import { useCallback, useEffect, useState } from 'react';
import {
  Alert,
  Box,
  Button,
  Card,
  CardContent,
  Chip,
  CircularProgress,
  IconButton,
  Paper,
  Snackbar,
  Stack,
  Table,
  TableBody,
  TableCell,
  TableContainer,
  TableHead,
  TableRow,
  Tooltip,
  Typography,
  useMediaQuery,
  useTheme,
} from '@mui/material';
import AddIcon from '@mui/icons-material/Add';
import EditOutlinedIcon from '@mui/icons-material/EditOutlined';
import DeleteOutlineIcon from '@mui/icons-material/DeleteOutline';
import KeyOutlinedIcon from '@mui/icons-material/KeyOutlined';
import LockOutlinedIcon from '@mui/icons-material/LockOutlined';

import { api, NodeInput, OpenWRTNode } from '../api/client';
import { NodeDialog } from '../components/NodeDialog';
import { useAuth } from '../context/AuthContext';

export function NodesPage() {
  const theme = useTheme();
  const isMobile = useMediaQuery(theme.breakpoints.down('md'));
  const { auth } = useAuth();
  const canEdit = auth?.can_edit ?? false;

  const [nodes, setNodes] = useState<OpenWRTNode[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [dialogOpen, setDialogOpen] = useState(false);
  const [editing, setEditing] = useState<OpenWRTNode | null>(null);
  const [snack, setSnack] = useState<string | null>(null);

  const loadNodes = useCallback(async () => {
    try {
      setError(null);
      const data = await api.listNodes();
      setNodes(data.nodes);
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to load nodes');
    } finally {
      setLoading(false);
    }
  }, []);

  useEffect(() => {
    void loadNodes();
  }, [loadNodes]);

  const handleSave = async (input: NodeInput) => {
    if (editing) {
      await api.updateNode(editing.id, input);
      setSnack(`Updated ${input.display_name}`);
    } else {
      await api.createNode(input);
      setSnack(`Added ${input.display_name}`);
    }
    await loadNodes();
  };

  const handleDelete = async (node: OpenWRTNode) => {
    if (!window.confirm(`Remove OpenWRT node "${node.display_name}" (${node.host})?`)) {
      return;
    }
    try {
      await api.deleteNode(node.id);
      setSnack(`Removed ${node.display_name}`);
      await loadNodes();
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Failed to delete node');
    }
  };

  const statusColor = (status: OpenWRTNode['status']) => {
    switch (status) {
      case 'online':
        return 'success';
      case 'error':
      case 'offline':
        return 'error';
      default:
        return 'default';
    }
  };

  return (
    <Stack spacing={2.5}>
      <Stack
        direction={{ xs: 'column', sm: 'row' }}
        justifyContent="space-between"
        alignItems={{ xs: 'stretch', sm: 'center' }}
        spacing={1.5}
      >
        <Box>
          <Typography variant="h5">OpenWRT Nodes</Typography>
          <Typography variant="body2" color="text.secondary">
            Manage registered OpenWRT routers and access points (SSH or ubus HTTP/HTTPS).
          </Typography>
        </Box>
        <Tooltip title={canEdit ? '' : 'Sign in as Admin to add or edit nodes'}>
          <span>
            <Button
              variant="contained"
              startIcon={canEdit ? <AddIcon /> : <LockOutlinedIcon />}
              disabled={!canEdit}
              onClick={() => {
                setEditing(null);
                setDialogOpen(true);
              }}
              fullWidth={isMobile}
            >
              Add Node
            </Button>
          </span>
        </Tooltip>
      </Stack>

      {error && <Alert severity="error">{error}</Alert>}

      {loading ? (
        <Box sx={{ display: 'flex', justifyContent: 'center', py: 6 }}>
          <CircularProgress />
        </Box>
      ) : nodes.length === 0 ? (
        <Card>
          <CardContent sx={{ textAlign: 'center', py: 5 }}>
            <Typography variant="h6" gutterBottom>
              No OpenWRT nodes yet
            </Typography>
            <Typography variant="body2" color="text.secondary" sx={{ mb: 2 }}>
              Add your gateway router or access points here, or place a <code>nodes.yaml</code> seed file in your mounted <code>/data</code> volume.
            </Typography>
            {canEdit && (
              <Button
                variant="contained"
                startIcon={<AddIcon />}
                onClick={() => {
                  setEditing(null);
                  setDialogOpen(true);
                }}
              >
                Add First Node
              </Button>
            )}
          </CardContent>
        </Card>
      ) : isMobile ? (
        <Stack spacing={1.5}>
          {nodes.map((node) => (
            <Card key={node.id}>
              <CardContent>
                <Stack direction="row" justifyContent="space-between" alignItems="flex-start" mb={1}>
                  <Box>
                    <Typography variant="subtitle1" fontWeight={600}>
                      {node.display_name}
                    </Typography>
                    <Typography variant="body2" color="text.secondary">
                      {node.host}:{node.port} ({node.transport.toUpperCase()})
                    </Typography>
                  </Box>
                  <Chip size="small" label={node.status} color={statusColor(node.status)} />
                </Stack>
                <Stack direction="row" spacing={1} flexWrap="wrap" useFlexGap mb={1.5}>
                  {node.role_override && <Chip size="small" variant="outlined" label={node.role_override} />}
                  <Chip size="small" variant="outlined" label={`source: ${node.source}`} />
                  {(node.has_password || node.has_ssh_key) && (
                    <Chip
                      size="small"
                      variant="outlined"
                      icon={<KeyOutlinedIcon />}
                      label={node.has_ssh_key ? 'SSH key' : 'Password'}
                    />
                  )}
                </Stack>
                {canEdit && (
                  <Stack direction="row" spacing={1} justifyContent="flex-end">
                    <Button
                      size="small"
                      startIcon={<EditOutlinedIcon />}
                      onClick={() => {
                        setEditing(node);
                        setDialogOpen(true);
                      }}
                    >
                      Edit
                    </Button>
                    <Button
                      size="small"
                      color="error"
                      startIcon={<DeleteOutlineIcon />}
                      onClick={() => void handleDelete(node)}
                    >
                      Remove
                    </Button>
                  </Stack>
                )}
              </CardContent>
            </Card>
          ))}
        </Stack>
      ) : (
        <TableContainer component={Paper} variant="outlined" sx={{ borderRadius: 4 }}>
          <Table>
            <TableHead>
              <TableRow>
                <TableCell>Node</TableCell>
                <TableCell>Host &amp; Transport</TableCell>
                <TableCell>Role</TableCell>
                <TableCell>Credentials</TableCell>
                <TableCell>Status</TableCell>
                <TableCell align="right">Actions</TableCell>
              </TableRow>
            </TableHead>
            <TableBody>
              {nodes.map((node) => (
                <TableRow key={node.id} hover>
                  <TableCell>
                    <Typography variant="body2" fontWeight={600}>
                      {node.display_name}
                    </Typography>
                    {node.tags.length > 0 && (
                      <Stack direction="row" spacing={0.5} mt={0.5}>
                        {node.tags.map((tag) => (
                          <Chip key={tag} size="small" label={tag} variant="outlined" />
                        ))}
                      </Stack>
                    )}
                  </TableCell>
                  <TableCell>
                    <Typography variant="body2">
                      {node.host}:{node.port}
                    </Typography>
                    <Typography variant="caption" color="text.secondary">
                      {node.transport.toUpperCase()}
                      {node.transport === 'ubus' && node.use_tls ? ' (HTTPS)' : ''} · {node.username}
                    </Typography>
                  </TableCell>
                  <TableCell>{node.role_override || node.facts?.inferred_role || 'Auto'}</TableCell>
                  <TableCell>
                    {node.has_ssh_key ? (
                      <Chip size="small" variant="outlined" icon={<KeyOutlinedIcon />} label="SSH key" />
                    ) : node.has_password ? (
                      <Chip size="small" variant="outlined" icon={<KeyOutlinedIcon />} label="Password" />
                    ) : (
                      <Typography variant="caption" color="text.secondary">
                        Not set
                      </Typography>
                    )}
                  </TableCell>
                  <TableCell>
                    <Chip size="small" label={node.status} color={statusColor(node.status)} />
                  </TableCell>
                  <TableCell align="right">
                    <Tooltip title={canEdit ? 'Edit node' : 'Admin required'}>
                      <span>
                        <IconButton
                          aria-label={`Edit ${node.display_name}`}
                          disabled={!canEdit}
                          onClick={() => {
                            setEditing(node);
                            setDialogOpen(true);
                          }}
                        >
                          <EditOutlinedIcon />
                        </IconButton>
                      </span>
                    </Tooltip>
                    <Tooltip title={canEdit ? 'Delete node' : 'Admin required'}>
                      <span>
                        <IconButton
                          aria-label={`Delete ${node.display_name}`}
                          color="error"
                          disabled={!canEdit}
                          onClick={() => void handleDelete(node)}
                        >
                          <DeleteOutlineIcon />
                        </IconButton>
                      </span>
                    </Tooltip>
                  </TableCell>
                </TableRow>
              ))}
            </TableBody>
          </Table>
        </TableContainer>
      )}

      <NodeDialog
        open={dialogOpen}
        editing={editing}
        onClose={() => setDialogOpen(false)}
        onSave={handleSave}
      />

      <Snackbar
        open={Boolean(snack)}
        autoHideDuration={3500}
        onClose={() => setSnack(null)}
        message={snack}
      />
    </Stack>
  );
}
