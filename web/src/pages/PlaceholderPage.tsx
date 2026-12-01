import { Card, CardContent, Chip, Stack, Typography } from '@mui/material';

interface PlaceholderPageProps {
  title: string;
  phase: string;
  description: string;
}

export function PlaceholderPage({ title, phase, description }: PlaceholderPageProps) {
  return (
    <Card>
      <CardContent sx={{ py: 4 }}>
        <Stack spacing={1.5} alignItems="flex-start">
          <Chip size="small" color="primary" variant="outlined" label={phase} />
          <Typography variant="h5">{title}</Typography>
          <Typography variant="body2" color="text.secondary">
            {description}
          </Typography>
        </Stack>
      </CardContent>
    </Card>
  );
}
