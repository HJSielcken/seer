package nl.sielcken.seer.core.model

/**
 * A folder with files of a title. [path] is the whole of it and [name] what to call it inside the folder above.
 * [files] are all in it, also in the folders inside, and [here] those that are in none of them.
 */
class FileFolder(val path: String, val name: String, val files: List<MediaFile>, val here: List<MediaFile>, val folders: List<FileFolder>) {
    val size: Long get() = files.sumOf { it.size }
}

/** The deepest folder that all [files] share, with the folders in it. A folder with only a folder in it is one with that. */
fun fileTree(files: List<MediaFile>): FileFolder = folder(files, 0)

/** What the page shows as rows are the folders in this one. When there is none, that is this folder itself, in the one above. */
fun FileFolder.asRows(): FileFolder {
    if (folders.isNotEmpty() || path == "/") return this
    val row = FileFolder(path, path.substringAfterLast('/'), files, here, folders)
    return FileFolder(path.substringBeforeLast('/').ifEmpty { "/" }, "", files, emptyList(), listOf(row))
}

private fun folder(files: List<MediaFile>, above: Int): FileFolder {
    val dirs = files.map { it.path.split('/').dropLast(1) }
    val shared = dirs.reduceOrNull { a, b -> a.zip(b).takeWhile { (x, y) -> x == y }.map { it.first } }.orEmpty()
    val (here, deeper) = files.zip(dirs).partition { (_, dir) -> dir.size == shared.size }
    val folders = deeper.groupBy({ (_, dir) -> dir[shared.size] }, { it.first }).values.map { folder(it, shared.size) }
    return FileFolder(shared.joinToString("/").ifEmpty { "/" }, shared.drop(above).joinToString("/"), files, here.map { it.first }, folders.sortedWith(compareBy(naturally) { it.name }))
}
