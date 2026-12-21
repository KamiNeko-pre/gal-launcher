export const COLLECTION_REORDER_TYPE = 'application/x-gal-launcher-collection-reorder';

export function isExternalFileDrag(data: Pick<DataTransfer, 'types'>) {
  return data.types.includes('Files') && !data.types.includes(COLLECTION_REORDER_TYPE);
}
