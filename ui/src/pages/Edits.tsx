/*
import { useEffect, useState } from 'react';
import { useDispatch } from 'react-redux';
import Button from '../components/Button';
import DashboardPage from '../components/Dashboard/DashboardPage';
import { FeedItem } from '../slices/feedsSlice';
import PageLoading from '../components/PageLoading';
import SimpleFeed, { SimpleFeedItem } from '../components/SimpleFeed';
import { mfetchjson } from '../helper';
import { useLoading } from '../hooks';
import { Comment } from '../serverTypes';
import { snackAlertError } from '../slices/mainSlice';
import { MemorizedComment } from './User/Comment';
import { AppDispatch } from '../store';
import { Post } from '../slices/postsSlice';
import { MemorizedComment } from './Comment';


interface SiteEditsState {
  comments: Comment[] | null;
  next: string | null;
}

interface EditFeedAPIResponse {
  items: {
    type: string;
    item: unknown;
  }[];
  next: string | null;
}


export default function Edits() {
  const handleFeedFetch = async (next: string | null | undefined = null) => {
    const feedId = '/api/edited?limit=25'; // partial endpoint
    const url = next === null ? feedId : `${feedId}&next=${next}`;
    const res = (await mfetchjson(url)) as EditFeedAPIResponse;
    const items = (res.items || []).map((item) => {
      if (item.type === 'post') {
        const post = item.item as Post;
        return new FeedItem(post, 'post', post.id);
      }
      if (item.type === 'comment') {
        const comment = item.item as Comment;
        return new FeedItem(comment, 'comment', comment.id);
      }
      throw new Error('unknown user-feed item type');
    });
    return {
      items,
      next: res.next,
    };
  };

  return (
    <Feed
      className="posts-feed"
      feedId={feedId}
      onFetch={handleFeedFetch}
      onRenderItem={handleRenderItem}
      infiniteScrollingDisabled={isInfiniteScrollingDisabled()}
      compact={compact}
    />
  )
}

*/