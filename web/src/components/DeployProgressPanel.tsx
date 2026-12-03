import { Alert, Box, Card, CardContent, Chip, CircularProgress, Stack, Typography } from '@mui/material';
import CheckCircleOutlineIcon from '@mui/icons-material/CheckCircleOutline';
import ErrorOutlineIcon from '@mui/icons-material/ErrorOutline';
import RadioButtonUncheckedIcon from '@mui/icons-material/RadioButtonUnchecked';

import { ReverseProxyDeployStep } from '../api/client';

interface DeployProgressPanelProps {
  steps: ReverseProxyDeployStep[];
  failedStep?: string | null;
  error?: string | null;
}

export function DeployProgressPanel({ steps, failedStep, error }: DeployProgressPanelProps) {
  if (steps.length === 0 && !error) return null;

  return (
    <Card variant="outlined">
      <CardContent sx={{ py: 1.75, '&:last-child': { pb: 1.75 } }}>
        <Stack spacing={1.25}>
          <Typography variant="subtitle2" fontWeight={600}>
            Deployment Progress
          </Typography>

          {error && (
            <Alert severity="error">
              {failedStep ? (
                <>
                  <strong>Failed on increment: {failedStep}</strong>
                  <br />
                </>
              ) : null}
              {error}
            </Alert>
          )}

          <Stack spacing={1}>
            {steps.map((s) => {
              const icon =
                s.status === 'done' ? (
                  <CheckCircleOutlineIcon color="success" fontSize="small" />
                ) : s.status === 'failed' ? (
                  <ErrorOutlineIcon color="error" fontSize="small" />
                ) : s.status === 'running' ? (
                  <CircularProgress size={16} thickness={5} />
                ) : (
                  <RadioButtonUncheckedIcon color="disabled" fontSize="small" />
                );

              return (
                <Box
                  key={s.step_id}
                  sx={{
                    p: 1,
                    borderRadius: 1.5,
                    border: 1,
                    borderColor:
                      s.status === 'failed'
                        ? 'error.main'
                        : s.status === 'running'
                          ? 'primary.main'
                          : 'divider',
                    bgcolor:
                      s.status === 'failed'
                        ? 'action.hover'
                        : s.status === 'running'
                          ? 'action.selected'
                          : 'transparent',
                  }}
                >
                  <Stack direction="row" alignItems="center" justifyContent="space-between" spacing={1}>
                    <Stack direction="row" alignItems="center" spacing={1} sx={{ minWidth: 0 }}>
                      {icon}
                      <Typography variant="body2" fontWeight={s.status === 'running' || s.status === 'failed' ? 600 : 400}>
                        {s.step_index}/{s.total_steps}. {s.title}
                      </Typography>
                    </Stack>
                    <Stack direction="row" alignItems="center" spacing={0.75} sx={{ flexShrink: 0 }}>
                      {typeof s.duration_ms === 'number' && s.duration_ms > 0 && (
                        <Typography variant="caption" color="text.secondary">
                          {s.duration_ms >= 1000 ? `${(s.duration_ms / 1000).toFixed(1)}s` : `${s.duration_ms}ms`}
                        </Typography>
                      )}
                      <Chip
                        size="small"
                        label={s.status}
                        color={
                          s.status === 'done'
                            ? 'success'
                            : s.status === 'failed'
                              ? 'error'
                              : s.status === 'running'
                                ? 'primary'
                                : 'default'
                        }
                        variant={s.status === 'pending' ? 'outlined' : 'filled'}
                      />
                    </Stack>
                  </Stack>

                  {s.error && (
                    <Typography variant="caption" color="error" sx={{ display: 'block', mt: 0.75, fontFamily: 'monospace', whiteSpace: 'pre-wrap' }}>
                      {s.error}
                    </Typography>
                  )}

                  {s.output && (
                    <Box
                      component="pre"
                      sx={{
                        m: 0,
                        mt: 0.75,
                        p: 1,
                        bgcolor: 'background.default',
                        borderRadius: 1,
                        fontSize: 11,
                        overflowX: 'auto',
                        maxHeight: 140,
                      }}
                    >
                      {s.output}
                    </Box>
                  )}
                </Box>
              );
            })}
          </Stack>
        </Stack>
      </CardContent>
    </Card>
  );
}
