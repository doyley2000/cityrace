package app.cityrace.android.feature.race

import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.media.MediaPlayer
import androidx.compose.foundation.Image
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.material3.MaterialTheme
import androidx.compose.material3.OutlinedButton
import androidx.compose.material3.Text
import androidx.compose.material3.TextButton
import androidx.compose.runtime.Composable
import androidx.compose.runtime.DisposableEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.key
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.produceState
import androidx.compose.runtime.remember
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.ImageBitmap
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.layout.ContentScale
import androidx.compose.ui.unit.dp
import app.cityrace.android.race.StoryCard
import java.io.File
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.withContext

/**
 * A stop's story or reward: text, pictures and audio. Pictures and audio are files of the bundle
 * on this phone ([assetFile] finds them), so they work without a connection. A file that is not
 * there, or that the phone cannot read, leaves its alt text or transcript in its place.
 */
@Composable
fun StoryCards(cards: List<StoryCard>, assetFile: suspend (String) -> File?) {
    Column(modifier = Modifier.fillMaxWidth(), verticalArrangement = Arrangement.spacedBy(8.dp)) {
        for (card in cards) {
            key(card) {
                card.heading?.let { Text(text = it, style = MaterialTheme.typography.titleSmall) }
                when (card.type) {
                    StoryCard.IMAGE -> Picture(card, assetFile)
                    StoryCard.AUDIO -> Audio(card, assetFile)
                    else -> card.body?.let { Text(text = it, style = MaterialTheme.typography.bodyLarge) }
                }
            }
        }
    }
}

@Composable
private fun Picture(card: StoryCard, assetFile: suspend (String) -> File?) {
    val picture by produceState<ImageBitmap?>(initialValue = null, card.assetId) {
        value = withContext(Dispatchers.IO) { card.assetId?.let { assetFile(it) }?.let(::decode)?.asImageBitmap() }
    }
    val shown = picture
    if (shown != null) {
        Image(
            bitmap = shown,
            contentDescription = card.description,
            contentScale = ContentScale.FillWidth,
            modifier = Modifier.fillMaxWidth()
        )
    } else {
        card.description?.let { Text(text = it, style = MaterialTheme.typography.bodyMedium) }
    }
    card.body?.let { Text(text = it, style = MaterialTheme.typography.bodySmall) }
}

/** Reads a picture at no more than about twice [MAX_WIDTH], so a large photo does not fill the memory. */
private fun decode(file: File): Bitmap? {
    val bounds = BitmapFactory.Options().apply { inJustDecodeBounds = true }
    BitmapFactory.decodeFile(file.path, bounds)
    var sample = 1
    while (bounds.outWidth / (sample * 2) >= MAX_WIDTH) sample *= 2
    return BitmapFactory.decodeFile(file.path, BitmapFactory.Options().apply { inSampleSize = sample })
}

private const val MAX_WIDTH = 1080

@Composable
private fun Audio(card: StoryCard, assetFile: suspend (String) -> File?) {
    var playing by remember(card.assetId) { mutableStateOf(false) }
    var looked by remember(card.assetId) { mutableStateOf(false) }
    val player by produceState<MediaPlayer?>(initialValue = null, card.assetId) {
        value = null
        val made = card.assetId?.let { assetFile(it) }?.let(::playerFor)
        value = made
        looked = true
        awaitDispose { made?.release() }
    }
    val ready = player
    DisposableEffect(ready) {
        ready?.setOnCompletionListener { playing = false }
        if (ready != null && card.autoplay) playing = ready.play(true)
        onDispose { playing = false }
    }
    if (ready != null) {
        OutlinedButton(onClick = { playing = ready.play(!playing) }) { Text(if (playing) "Pause" else "Play") }
    } else if (looked) {
        Text(text = "This audio cannot be played on this phone.", style = MaterialTheme.typography.bodySmall)
    }
    card.description?.let { transcript ->
        // Without the audio the transcript is the story, so it is open from the start.
        var open by rememberSaveable(card.assetId) { mutableStateOf(false) }
        if (open || (looked && ready == null)) {
            Text(text = transcript, style = MaterialTheme.typography.bodyMedium)
        }
        if (ready != null) {
            TextButton(onClick = { open = !open }) { Text(if (open) "Hide the transcript" else "Read the transcript") }
        }
    }
}

/** A player for an audio file of the bundle, or null when the phone cannot read it. */
private fun playerFor(file: File): MediaPlayer? {
    val player = MediaPlayer()
    return try {
        player.setDataSource(file.path)
        player.prepare()
        player
    } catch (_: Exception) {
        player.release()
        null
    }
}

/** Starts or pauses, and says whether it is playing now. A player that has been let go stays silent. */
private fun MediaPlayer.play(on: Boolean): Boolean = try {
    if (on) start() else pause()
    on
} catch (_: IllegalStateException) {
    false
}
