export interface Site {
  title: string
  description: string
  publicUrl: string
}

export interface PostSummary {
  id: string
  title: string
  slug: string
  excerpt: string
  tags: string[]
  status: 'draft' | 'published'
  createdAt: string
  updatedAt: string
  publishedAt: string | null
  commentCount: number
  readingMinutes?: number
}

export interface Comment {
  id: string
  author: string
  content: string
  createdAt: string
  status: 'pending' | 'approved' | 'rejected'
  approved: boolean
  reviewedAt: string | null
  postId?: string
  postSlug?: string
  postTitle?: string
}

export interface Post extends PostSummary {
  content: string
  comments: Comment[]
}
