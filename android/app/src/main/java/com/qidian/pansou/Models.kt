package com.qidian.pansou

data class UnifiedResource(
    val id: String = "",
    val title: String = "",
    val category: String = "",
    val size: String = "",
    val updatedAt: String = "",
    val bestStatus: String = "",
    val from99Pan: Boolean = false,
    val platforms: List<String> = emptyList(),
    val sources: List<String> = emptyList(),
    val links: List<ResourceLink> = emptyList()
)

data class ResourceLink(
    val id: String = "",
    val platform: String = "",
    val url: String = "",
    val shareId: String = "",
    val pwd: String = "",
    val status: String = "",
    val sources: List<String> = emptyList()
)
